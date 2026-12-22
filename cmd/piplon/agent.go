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

The config needs the city the map shows:

  agent:
    city: Falkenstein
    country: DE

--join asks the hub for a token the first time and keeps it in
piplon-agent.token next to the store. --dry-run prints the report of the last
hour that ended, exactly as it would be sent, and sends nothing.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg, err := loadConfig(path, nil)
			if err != nil {
				return err
			}
			if cfg.Agent.City == "" || cfg.Agent.Country == "" {
				return errors.New("agent.city and agent.country are not set: add the city the map shows to your config, for example\n" +
					"  agent:\n    city: Falkenstein\n    country: DE")
			}
			if dry {
				return agentDryRun(cmd.Context(), cfg, cmd.OutOrStdout(), cmd.ErrOrStderr())
			}
			tokenPath := agent.TokenFile(cfg.Agent.TokenFile, cfg.Store.Path)
			token, err := agentToken(cmd.Context(), cfg, tokenPath, join, cmd.OutOrStdout())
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
						return buildReport(ctx, db, cfg, sc, hour)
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

// agentToken reads the token, or with join asks the hub for one and keeps it.
func agentToken(ctx context.Context, cfg *config.Config, path string, join bool, out io.Writer) (string, error) {
	token, err := agent.ReadToken(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return token, err
	}
	if !join {
		return "", fmt.Errorf("this host has not joined the map (no %s): run piplon agent --join", path)
	}
	id, token, err := agent.NewClient(cfg.Agent.Hub).Enrol(ctx, cfg.Agent.City, cfg.Agent.Country)
	if err != nil {
		return "", err
	}
	if err := agent.WriteToken(path, token); err != nil {
		return "", fmt.Errorf("joined as %s, but the token could not be kept: %w", id, err)
	}
	host := cfg.Agent.Hub
	if u, err := url.Parse(host); err == nil {
		host = u.Host
	}
	_, err = fmt.Fprintf(out, "Joined %s as %s, in %s (%s). The token is in %s: keep it, it is what makes these reports yours.\n"+
		"The map shows this probe after 24 hours of reports.\n", host, id, cfg.Agent.City, cfg.Agent.Country, path)
	return token, err
}

// buildReport is the report of hour, from the store.
func buildReport(ctx context.Context, db *store.DB, cfg *config.Config, sc *scenario.Scenario, hour time.Time) (aggregate.Report, error) {
	samples, err := db.Samples(ctx, store.Query{Since: hour, Until: hour.Add(time.Hour + turnsGrace)})
	if err != nil {
		return aggregate.Report{}, err
	}
	incidents, err := db.Incidents(ctx, hour)
	if err != nil {
		return aggregate.Report{}, err
	}
	return agent.Build(agent.Input{Hour: hour, Version: version.Version, City: cfg.Agent.City, Country: cfg.Agent.Country,
		Targets: cfg.Targets, Samples: samples, Incident: incidents, CacheFrom: sc.Cache.ExpectHitFromTurn}), nil
}

// agentDryRun prints the report of the last hour that ended, and says which
// targets are never reported.
func agentDryRun(ctx context.Context, cfg *config.Config, out, errw io.Writer) error {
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
	rep, err := buildReport(ctx, db, cfg, sc, hour)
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
