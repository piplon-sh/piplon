package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"

	"github.com/piplon-sh/piplon/internal/agent"
	"github.com/piplon-sh/piplon/internal/aggregate"
	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/scenario"
	"github.com/piplon-sh/piplon/internal/store"
	"github.com/piplon-sh/piplon/internal/version"
)

// turnsGrace is how long after the end of an hour the turns of a probe that
// started in it may still be stored.
const turnsGrace = 15 * time.Minute

func newAgentCmd() *cobra.Command {
	var (
		path      string
		join, dry bool
	)
	cmd := &cobra.Command{
		Use:   "agent",
		Short: "Probe on a schedule, as piplon run, and send hourly aggregates to the map on piplon.sh",
		Long: `Probe on a schedule, as piplon run does, and once an hour send the map the
counts and percentiles of the hour that ended: no key, no prompt, no answer,
no URL, no target name (docs/AGENT.md). Only targets of a public endpoint are
reported: the Anthropic API, OpenAI, OpenRouter and Bedrock.

The map shows the city and country of agent.city and agent.country. Without
them, the hub detects both from the address the probe joins from, and the
agent keeps them next to its token.

--join asks the hub for a token the first time and keeps it in
piplon-agent.token next to the store. --dry-run prints the report of the last
hour that ended, exactly as it would be sent, and sends nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(path, nil)
			if err != nil {
				return err
			}
			tokenPath := agent.TokenFile(cfg.Agent.TokenFile, cfg.Store.Path)
			if dry {
				place, err := agentPlace(cfg, tokenPath)
				if err != nil {
					return err
				}
				return agentDryRun(cmd.Context(), cfg, place, cmd.OutOrStdout(), cmd.ErrOrStderr())
			}
			token, place, err := agentToken(cmd.Context(), cfg, tokenPath, join, cmd.OutOrStdout())
			if err != nil {
				return err
			}
			side := func(ctx context.Context, cfg *config.Config, sc *scenario.Scenario, db *store.DB) {
				p := &agent.Pusher{
					Client:    agent.NewClient(cfg.Agent.Hub),
					Token:     token,
					StateFile: tokenPath + ".last",
					Log:       logFrom(ctx),
					Build: func(ctx context.Context, hour time.Time) (aggregate.Report, error) {
						return buildReport(ctx, db, cfg, place, sc, hour)
					},
				}
				p.Run(ctx)
			}
			if f, ok := cmd.OutOrStdout().(*os.File); ok && term.IsTerminal(f.Fd()) {
				view := &liveTable{w: f, width: func() int { return termWidth(f) }}
				return runWith(withLog(cmd.Context(), view.logger()), path, view.logger(), view, side)
			}
			log := newLogger(cmd.ErrOrStderr())
			return runWith(withLog(cmd.Context(), log), path, log, nil, side)
		},
	}
	f := cmd.Flags()
	f.StringVarP(&path, "config", "c", defaultConfig, "path to the config file")
	f.BoolVar(&join, "join", false, "join the map: ask the hub for a token if this host has none yet")
	f.BoolVar(&dry, "dry-run", false, "print the report of the last hour that ended, and send nothing")
	cmd.MarkFlagsMutuallyExclusive("join", "dry-run")
	return cmd
}

// agentPlace is where the map shows this probe: agent.city and
// agent.country, or the place the hub detected when it joined.
func agentPlace(cfg *config.Config, tokenPath string) (agent.Place, error) {
	if cfg.Agent.City != "" {
		return agent.Place{City: cfg.Agent.City, Country: cfg.Agent.Country}, nil
	}
	p, err := agent.ReadPlace(agent.PlaceFile(tokenPath))
	if errors.Is(err, fs.ErrNotExist) {
		return agent.Place{}, errors.New("this probe has no city yet: run piplon agent --join for the hub to detect it, " +
			"or set agent.city and agent.country")
	}
	return p, err
}

// agentToken reads the token and the place, or with join asks the hub for a
// token, and for the place when the config has none, and keeps them.
func agentToken(ctx context.Context, cfg *config.Config, path string, join bool, out io.Writer) (string, agent.Place, error) {
	token, err := agent.ReadToken(path)
	if !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return "", agent.Place{}, err
		}
		place, err := agentPlace(cfg, path)
		return token, place, err
	}
	if !join {
		return "", agent.Place{}, fmt.Errorf("this host has not joined the map (no %s): run piplon agent --join", path)
	}
	j, err := agent.NewClient(cfg.Agent.Hub).Enrol(ctx, agent.Place{City: cfg.Agent.City, Country: cfg.Agent.Country})
	if err != nil {
		return "", agent.Place{}, err
	}
	if err := agent.WriteToken(path, j.Token); err != nil {
		return "", agent.Place{}, fmt.Errorf("joined as %s, but the token could not be kept: %w", j.Agent, err)
	}
	if cfg.Agent.City == "" {
		if err := agent.WritePlace(agent.PlaceFile(path), j.Place); err != nil {
			return "", agent.Place{}, fmt.Errorf("joined as %s, but its city could not be kept: %w", j.Agent, err)
		}
	}
	host := cfg.Agent.Hub
	if u, err := url.Parse(host); err == nil {
		host = u.Host
	}
	var msg strings.Builder
	fmt.Fprintf(&msg, "Joined %s as %s, in %s (%s).", host, j.Agent, j.Place.City, j.Place.Country)
	if j.Detected {
		fmt.Fprintf(&msg, " The hub found this city from the address of this host. To show another one, "+
			"set agent.city and agent.country, remove %s and join again.", path)
	}
	fmt.Fprintf(&msg, "\nThe token is in %s. Keep it, it is what makes these reports yours.\n", path)
	if !j.CountryVerified {
		fmt.Fprintf(&msg, "This host does not connect from %s, so the map leaves the probe out until the maintainers of %s verify it. "+
			"A VPN or a host abroad does that: say so in an issue.\n", j.Place.Country, host)
	} else {
		msg.WriteString("The map shows this probe after 24 hours of reports.\n")
	}
	_, err = io.WriteString(out, msg.String())
	return j.Token, j.Place, err
}

// buildReport is the report of hour, from the store.
func buildReport(ctx context.Context, db *store.DB, cfg *config.Config, place agent.Place, sc *scenario.Scenario, hour time.Time) (aggregate.Report, error) {
	samples, err := db.Samples(ctx, store.Query{Since: hour, Until: hour.Add(time.Hour + turnsGrace)})
	if err != nil {
		return aggregate.Report{}, err
	}
	incidents, err := db.Incidents(ctx, hour)
	if err != nil {
		return aggregate.Report{}, err
	}
	return agent.Build(agent.Input{Hour: hour, Version: version.Version, City: place.City, Country: place.Country,
		Targets: cfg.Targets, Samples: samples, Incident: incidents, CacheFrom: sc.Cache.ExpectHitFromTurn}), nil
}

// agentDryRun prints the report of the last hour that ended, and says which
// targets are never reported.
func agentDryRun(ctx context.Context, cfg *config.Config, place agent.Place, out, errw io.Writer) error {
	sc, err := scenario.Load(cfg.Scenario)
	if err != nil {
		return err
	}
	db, err := store.Open(ctx, cfg.Store.Path)
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()
	hour := time.Now().UTC().Truncate(time.Hour).Add(-time.Hour)
	rep, err := buildReport(ctx, db, cfg, place, sc, hour)
	if err != nil {
		return err
	}
	for _, t := range cfg.Targets {
		if _, ok := agent.Endpoint(t); !ok {
			fmt.Fprintf(errw, "target %s: not a public endpoint, never reported\n", t.Name) //nolint:errcheck // a hint on stderr
		}
	}
	if len(rep.Targets) == 0 {
		_, err := fmt.Fprintf(errw, "no probe of a public endpoint in the hour from %s: nothing would be sent\n", hour.Format(time.RFC3339))
		return err
	}
	if err := rep.Validate(); err != nil {
		return fmt.Errorf("the report of %s breaks the contract, it would not be sent: %w", hour.Format(time.RFC3339), err)
	}
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(rep)
}

type logKey struct{}

func withLog(ctx context.Context, log *slog.Logger) context.Context {
	return context.WithValue(ctx, logKey{}, log)
}

func logFrom(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(logKey{}).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}
