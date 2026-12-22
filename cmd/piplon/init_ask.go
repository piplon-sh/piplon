package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/spf13/cobra"
)

// errNoAnswer is returned when the input ends before the questions do.
var errNoAnswer = errors.New("init: no answer, input closed")

// varName is what a variable name written as ${VAR} may be.
var varName = regexp.MustCompile(`^[A-Z_][A-Z0-9_]*$`)

// notifyDefaults is the variable offered for each notification channel.
var notifyDefaults = map[string]string{"slack": "SLACK_WEBHOOK", "discord": "DISCORD_WEBHOOK", "webhook": "PIPLON_WEBHOOK_URL"}

// interactive reports whether piplon init asks its questions: only when
// both its input and its output are a terminal, so CI and pipes get the
// file without questions.
func interactive(cmd *cobra.Command) bool {
	in, ok := cmd.InOrStdin().(*os.File)
	if !ok || !term.IsTerminal(in.Fd()) {
		return false
	}
	out, ok := cmd.OutOrStdout().(*os.File)
	return ok && term.IsTerminal(out.Fd())
}

// prompter asks questions one line at a time. Once the input has ended,
// every question returns errNoAnswer through err.
type prompter struct {
	in  *bufio.Reader
	out io.Writer
	err error
}

func newPrompter(in io.Reader, out io.Writer) *prompter {
	return &prompter{in: bufio.NewReader(in), out: out}
}

// say writes to the terminal; a failed write ends the questions.
func (p *prompter) say(format string, a ...any) {
	if p.err != nil {
		return
	}
	if _, err := fmt.Fprintf(p.out, format, a...); err != nil {
		p.err = fmt.Errorf("init: %w", err)
	}
}

// line asks q and returns the answer, trimmed.
func (p *prompter) line(q string) string {
	if p.err != nil {
		return ""
	}
	p.say("%s", q)
	if p.err != nil {
		return ""
	}
	s, err := p.in.ReadString('\n')
	if err != nil && (s == "" || !errors.Is(err, io.EOF)) {
		p.err = errNoAnswer
		return ""
	}
	return strings.TrimSpace(s)
}

// yes asks a yes or no question; an empty answer is def.
func (p *prompter) yes(q string, def bool) bool {
	hint := " [y/N] "
	if def {
		hint = " [Y/n] "
	}
	for p.err == nil {
		switch strings.ToLower(p.line(q + hint)) {
		case "":
			return def
		case "y", "yes", "o", "oui":
			return true
		case "n", "no", "non":
			return false
		}
		p.say("  Answer y or n.\n")
	}
	return false
}

// text asks q until check accepts the answer; an empty answer is def.
// check returns why an answer is refused, or "".
func (p *prompter) text(q, def string, check func(string) string) string {
	if def != "" {
		q += " [" + def + "]"
	}
	for p.err == nil {
		a := p.line(q + ": ")
		if a == "" {
			a = def
		}
		why := check(a)
		if why == "" {
			return a
		}
		p.say("  %s\n", why)
	}
	return ""
}

// askInit asks, in this order, which providers to probe, a gateway of the
// user's own, and a notification channel. It never asks for a key: only
// the name of the variable that holds it.
func askInit(p *prompter, env initEnv) (initPlan, error) {
	plan := planFromEnv(env)
	p.say("piplon init asks a few questions, then writes the file. Keys found are chosen already;\n")
	p.say("each model offered is one piplon has a real recording of. No key is asked for, read or written.\n")
	p.say("\n")
	for p.err == nil {
		plan.Anthropic = p.yes("Probe the Anthropic API, claude-haiku-5-5, key from ANTHROPIC_API_KEY?", env.Anthropic)
		plan.OpenRouter = p.yes("Probe OpenRouter, anthropic/claude-haiku-5.5, key from OPENROUTER_API_KEY?", env.OpenRouter)
		plan.Bedrock = p.yes("Probe Amazon Bedrock, eu.anthropic.claude-sonnet-4-6, AWS credentials from the default chain?", env.bedrock())
		if plan.Bedrock && !env.bedrock() {
			plan.Region = p.text("  Its EU region", "eu-west-1", func(r string) string {
				if !euRegion.MatchString(r) {
					return "An EU region, such as eu-west-1: the model is an EU inference profile."
				}
				return ""
			})
		}
		plan.Compare = plan.Anthropic && plan.OpenRouter &&
			p.yes("Compare OpenRouter with anthropic-direct, the same request in the same cycle?", true)
		plan.Gateway = askGateway(p, plan.Anthropic)
		if plan.Anthropic || plan.OpenRouter || plan.Bedrock || plan.Gateway != nil {
			break
		}
		p.say("  Choose at least one target to probe.\n")
	}
	kind := strings.ToLower(p.text("Send alerts to slack, discord, webhook or none", "none", oneOf("slack", "discord", "webhook", "none")))
	if kind != "none" && p.err == nil {
		plan.Notify = &initNotify{Kind: kind, Var: p.text("  Variable holding its URL", notifyDefaults[kind], checkVar)}
	}
	p.say("\n")
	return plan, p.err
}

// askGateway asks for an OpenAI-compatible gateway of the user's own: nil
// when there is none.
func askGateway(p *prompter, anthropic bool) *initGateway {
	u := p.text("URL of a gateway of your own, OpenAI-compatible, such as https://litellm.internal/v1 (empty for none)", "", checkURL)
	if u == "" || p.err != nil {
		return nil
	}
	g := &initGateway{URL: u}
	g.KeyVar = p.text("  Variable holding its key", "GATEWAY_API_KEY", checkVar)
	g.Model = p.text("  The model's name at the gateway", "claude-haiku-5-5", checkModel)
	g.Compare = anthropic && p.yes("  Compare it with anthropic-direct, the same request in the same cycle?", true)
	return g
}

func checkVar(s string) string {
	if !varName.MatchString(s) {
		return "A variable name, such as GATEWAY_API_KEY: capitals, digits and _. Not the key itself."
	}
	return ""
}

// checkURL accepts an http or https URL with a host, or nothing.
func checkURL(s string) string {
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil ||
		strings.ContainsAny(s, " #${}\"'") {
		return "An http or https URL with a host, with no key in it, such as https://litellm.internal/v1."
	}
	return ""
}

// checkModel accepts a model name that is safe to write unquoted in YAML.
func checkModel(s string) string {
	if s == "" || strings.ContainsAny(s, " #{}[],&*!|>'\"%@`") {
		return "A model name, such as claude-haiku-5-5, with no spaces."
	}
	return ""
}

func oneOf(choices ...string) func(string) string {
	return func(s string) string {
		for _, c := range choices {
			if strings.EqualFold(s, c) {
				return ""
			}
		}
		return "One of " + strings.Join(choices, ", ") + "."
	}
}
