package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/piplon-sh/piplon/internal/aggregate"
	"github.com/piplon-sh/piplon/internal/version"
)

// Errors a push can end with. ErrRefused: the hub will not take this
// report, sending it again is useless. ErrRevoked: the hub refuses the
// token, no report will be taken until the agent joins again.
var (
	ErrRefused = errors.New("report refused")
	ErrRevoked = errors.New("token refused")
)

// tokenRE is what a hub token looks like; anything else in the token file
// is not sent.
var tokenRE = regexp.MustCompile(`^pt_[A-Za-z0-9_-]{43}$`)

// maxAnswer bounds what is read of a hub answer.
const maxAnswer = 16 << 10

// Client talks to one hub.
type Client struct {
	Hub  string // base URL, such as https://piplon.sh
	HTTP *http.Client
}

// NewClient is a client for hub with a 30 s timeout per request.
func NewClient(hub string) *Client {
	return &Client{Hub: strings.TrimRight(hub, "/"), HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// Joined is the hub's answer to an enrolment.
type Joined struct {
	Agent, Token string
	// Place is where the map shows the probe: the one asked for, or the one
	// the hub detected when none was.
	Place Place
	// Detected is true when the hub chose the place from the address the
	// probe joined from.
	Detected bool
	// CountryVerified is false when the country asked for is not the one
	// the probe joined from: the map leaves it out until the hub's
	// maintainers verify it.
	CountryVerified bool
}

// Enrol asks the hub for a token for a probe at place. With an empty place
// the hub detects the city and country from the address the request comes
// from. The token is returned once and never again.
func (c *Client) Enrol(ctx context.Context, place Place) (Joined, error) {
	asked := map[string]string{}
	if place.City != "" || place.Country != "" {
		asked = map[string]string{"city": place.City, "country": place.Country}
	}
	body, _ := json.Marshal(asked) // strings only: cannot fail
	var out struct {
		Agent           string `json:"agent"`
		Token           string `json:"token"`
		City            string `json:"city"`
		Country         string `json:"country"`
		Detected        bool   `json:"detected"`
		CountryVerified *bool  `json:"country_verified"`
	}
	status, answer, err := c.post(ctx, "/v1/enroll", "", body)
	if err != nil {
		return Joined{}, fmt.Errorf("join %s: %w", c.Hub, err)
	}
	if status != http.StatusCreated {
		return Joined{}, fmt.Errorf("join %s: %s", c.Hub, hubError(status, answer))
	}
	if json.Unmarshal(answer, &out) != nil || !tokenRE.MatchString(out.Token) {
		return Joined{}, fmt.Errorf("join %s: the hub answered without a token", c.Hub)
	}
	j := Joined{Agent: out.Agent, Token: out.Token, Place: Place{City: out.City, Country: out.Country},
		Detected: out.Detected, CountryVerified: out.CountryVerified == nil || *out.CountryVerified}
	if j.Place.City == "" && j.Place.Country == "" {
		j.Place = place // a hub that does not echo the place keeps the one asked for
	}
	if !j.Place.Valid() {
		return Joined{}, fmt.Errorf("join %s: the hub answered with a place a report cannot carry: %q, %q", c.Hub, j.Place.City, j.Place.Country)
	}
	return j, nil
}

// Push sends one report. It returns ErrRefused or ErrRevoked wrapped when
// the hub said no for good, and any other error when sending it again later
// may work.
func (c *Client) Push(ctx context.Context, token string, rep aggregate.Report) error {
	body, err := json.Marshal(rep)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrRefused, err)
	}
	status, answer, err := c.post(ctx, "/v1/reports", token, body)
	if err != nil {
		return err
	}
	switch status {
	case http.StatusAccepted, http.StatusOK:
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%w: %s", ErrRevoked, hubError(status, answer))
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge:
		return fmt.Errorf("%w: %s", ErrRefused, hubError(status, answer))
	}
	return errors.New(hubError(status, answer))
}

func (c *Client) post(ctx context.Context, path, token string, body []byte) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Hub+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "piplon/"+version.Version)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		// The URL is the hub's, and carries no secret: the error says enough.
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return 0, nil, err
	}
	return resp.StatusCode, answer, nil
}

// hubError is the hub's one-line error, or the status when it gave none.
func hubError(status int, answer []byte) string {
	var e struct {
		Error string `json:"error"`
	}
	msg := fmt.Sprintf("http %d", status)
	if json.Unmarshal(answer, &e) == nil && e.Error != "" {
		r := []rune(e.Error)
		if len(r) > 200 {
			r = append(r[:200], '…')
		}
		msg += ": " + string(r)
	}
	return msg
}

// TokenFile is where the token is kept: path when set, else
// piplon-agent.token next to the store.
func TokenFile(path, storePath string) string {
	if path != "" {
		return path
	}
	return filepath.Join(filepath.Dir(storePath), "piplon-agent.token")
}

// Place is where the map shows a probe.
type Place struct {
	City    string `json:"city"`
	Country string `json:"country"` // ISO 3166-1 alpha-2, upper case
}

// Valid reports whether a report may carry p.
func (p Place) Valid() bool { return aggregate.ValidCity(p.City) && aggregate.ValidCountry(p.Country) }

// PlaceFile is where an agent keeps the place the hub detected for it,
// next to its token.
func PlaceFile(tokenPath string) string { return tokenPath + ".place" }

// ReadPlace reads the place at path; fs.ErrNotExist when there is none.
func ReadPlace(path string) (Place, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the path is chosen by the operator
	if err != nil {
		return Place{}, err
	}
	var p Place
	if json.Unmarshal(data, &p) != nil || !p.Valid() {
		return Place{}, fmt.Errorf("%s does not hold a city and a country: set agent.city and agent.country", path)
	}
	return p, nil
}

// WritePlace saves p at path.
func WritePlace(path string, p Place) error {
	data, _ := json.Marshal(p) // two strings: cannot fail
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

// ReadToken reads the token at path; fs.ErrNotExist when the agent never
// joined.
func ReadToken(path string) (string, error) {
	data, err := os.ReadFile(path) //nolint:gosec // the path is chosen by the operator
	if err != nil {
		return "", err
	}
	t := strings.TrimSpace(string(data))
	if !tokenRE.MatchString(t) {
		return "", fmt.Errorf("%s does not hold a piplon token: remove it and run piplon agent --join again", path)
	}
	return t, nil
}

// WriteToken saves token at path, readable by its owner only, and never
// over an existing file.
func WriteToken(path, token string) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) //nolint:gosec // see above
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s exists: remove it to join again", path)
	}
	if err != nil {
		return err
	}
	if _, err := f.WriteString(token + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}
