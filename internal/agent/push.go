package agent

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"strings"
	"time"

	"github.com/piplon-sh/piplon/internal/aggregate"
)

const (
	// settle is how long after the end of an hour its report is built: the
	// probes that started just before it have ended.
	settle = 2 * time.Minute
	// spread spreads the agents' pushes over a few minutes.
	spread = 3 * time.Minute
	// retryAfter is the wait after a push that may work later.
	retryAfter = 5 * time.Minute
	// catchUp is how far back an agent that was stopped sends the hours it
	// missed.
	catchUp = 24 * time.Hour
)

// Pusher sends one report an hour, for each hour that ended, and the hours it
// missed while stopped, up to a day.
type Pusher struct {
	Client    *Client
	Token     string
	Build     func(ctx context.Context, hour time.Time) (aggregate.Report, error)
	StateFile string // the last hour handled, so a restart does not send it twice
	Log       *slog.Logger
	Now       func() time.Time // time.Now when nil
}

// Run pushes until ctx ends, or until the hub refuses the token.
func (p *Pusher) Run(ctx context.Context) {
	for {
		wait, err := p.Once(ctx)
		if errors.Is(err, ErrRevoked) {
			p.Log.Error("the hub refuses this agent's token: reports are no longer sent; remove the token file and run piplon agent --join",
				"err", err)
			return
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// Once handles every hour due and returns how long to wait before the next
// call: until the next hour has ended and settled, or retryAfter when a push
// failed and may work later.
func (p *Pusher) Once(ctx context.Context) (time.Duration, error) {
	now := p.now().UTC()
	latest := now.Add(-settle).Truncate(time.Hour).Add(-time.Hour) // the last hour that ended and settled
	from := latest.Add(-catchUp + time.Hour)
	if last, ok := p.last(); ok && !last.Before(from) {
		from = last.Add(time.Hour)
	}
	for h := from; !h.After(latest); h = h.Add(time.Hour) {
		if err := p.hour(ctx, h); err != nil {
			if errors.Is(err, ErrRevoked) {
				return 0, err
			}
			p.Log.Warn("report not sent, retrying in 5 minutes", "hour", h.Format(time.RFC3339), "err", err)
			return retryAfter, nil
		}
		p.save(h)
	}
	next := latest.Add(2 * time.Hour).Add(settle).Add(rand.N(spread)) //nolint:gosec // spreading load, not security
	return next.Sub(now), nil
}

// hour builds, checks and sends the report of hour. A report the hub refuses
// for good, or one with no target, counts as handled.
func (p *Pusher) hour(ctx context.Context, hour time.Time) error {
	rep, err := p.Build(ctx, hour)
	if err != nil {
		return err
	}
	if len(rep.Targets) == 0 {
		p.Log.Debug("no probe of a public endpoint in the hour, nothing sent", "hour", hour.Format(time.RFC3339))
		return nil
	}
	if err := rep.Validate(); err != nil {
		p.Log.Error("report not sent: it breaks the contract", "hour", hour.Format(time.RFC3339), "err", err)
		return nil
	}
	err = p.Client.Push(ctx, p.Token, rep)
	switch {
	case err == nil:
		p.Log.Info("report sent", "hour", hour.Format(time.RFC3339), "targets", len(rep.Targets))
		return nil
	case errors.Is(err, ErrRefused):
		p.Log.Error("report refused by the hub", "hour", hour.Format(time.RFC3339), "err", err)
		return nil
	}
	return err
}

func (p *Pusher) last() (time.Time, bool) {
	data, err := os.ReadFile(p.StateFile) //nolint:gosec // the path is chosen by the operator
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
	return t.UTC(), err == nil
}

func (p *Pusher) save(hour time.Time) {
	if err := os.WriteFile(p.StateFile, []byte(hour.Format(time.RFC3339)+"\n"), 0o600); err != nil {
		p.Log.Warn("cannot record the last hour sent", "err", fmt.Errorf("%s: %w", p.StateFile, err))
	}
}

func (p *Pusher) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}
