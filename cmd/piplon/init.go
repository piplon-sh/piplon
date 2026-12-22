package main

import (
	"bytes"
	_ "embed" // the config template
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"strings"
	"text/template"

	"github.com/spf13/cobra"
)

//go:embed init.yaml.tmpl
var initTemplate string

var initTmpl = template.Must(template.New("init").Parse(initTemplate))

// awsCredentialVars are the variables that show AWS credentials in the
// environment, for a Bedrock target. ~/.aws is never read.
var awsCredentialVars = []string{"AWS_PROFILE", "AWS_ACCESS_KEY_ID", "AWS_WEB_IDENTITY_TOKEN_FILE",
	"AWS_CONTAINER_CREDENTIALS_RELATIVE_URI", "AWS_CONTAINER_CREDENTIALS_FULL_URI"}

// euRegion matches the regions whose Bedrock target uses the EU inference
// profile piplon has a recording of.
var euRegion = regexp.MustCompile(`^eu-[a-z]+-[0-9]$`)

// anyRegion matches what an AWS region name looks like; anything else in
// AWS_REGION is ignored, so the file only ever gets a region name.
var anyRegion = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-[0-9]$`)

// initEnv is what piplon init found: which variables are set, never their
// values, and the AWS region.
type initEnv struct {
	Anthropic, OpenRouter, OpenAI, AWS bool
	Region                             string // "" when unset; kept only when it looks like a region
}

// detect reads which variables lookup has set, and the AWS region.
func detect(lookup func(string) (string, bool)) initEnv {
	set := func(name string) bool { v, ok := lookup(name); return ok && v != "" }
	env := initEnv{Anthropic: set("ANTHROPIC_API_KEY"), OpenRouter: set("OPENROUTER_API_KEY"), OpenAI: set("OPENAI_API_KEY")}
	for _, v := range awsCredentialVars {
		env.AWS = env.AWS || set(v)
	}
	for _, v := range []string{"AWS_REGION", "AWS_DEFAULT_REGION"} {
		if r, ok := lookup(v); ok && anyRegion.MatchString(r) {
			env.Region = r
			break
		}
	}
	return env
}

// bedrock reports whether a Bedrock target is written active: credentials
// and an EU region.
func (e initEnv) bedrock() bool { return e.AWS && euRegion.MatchString(e.Region) }

// initPlan is what piplon init writes: the targets written active, the
// others commented out, and what only the questions can add.
type initPlan struct {
	Anthropic, OpenRouter, Bedrock bool
	Region                         string // the Bedrock target's
	Compare                        bool   // openrouter is compared with anthropic-direct
	Gateway                        *initGateway
	Notify                         *initNotify
}

// initGateway is an OpenAI-compatible gateway of the user's own.
type initGateway struct {
	URL, KeyVar, Model string
	Compare            bool // with anthropic-direct, with cache markers
}

// initNotify is one notification channel, its URL in a variable.
type initNotify struct{ Kind, Var string }

// planFromEnv is the plan without questions: a target for each key found.
func planFromEnv(env initEnv) initPlan {
	p := initPlan{Anthropic: env.Anthropic, OpenRouter: env.OpenRouter, Bedrock: env.bedrock(),
		Region: "eu-west-1", Compare: env.Anthropic}
	if p.Bedrock {
		p.Region = env.Region
	}
	return p
}

func newInitCmd() *cobra.Command {
	var path string
	cmd := &cobra.Command{
		Use:   "init",
		Short: "Write a piplon.yaml for the keys found in the environment",
		Long: "Write a commented piplon.yaml with a target for each key found in the environment:\n" +
			"ANTHROPIC_API_KEY, OPENROUTER_API_KEY, and AWS credentials with an EU AWS_REGION.\n" +
			"The file names the variables, never their values. An existing file is never overwritten.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			env, out := detect(os.LookupEnv), cmd.OutOrStdout()
			if !interactive(cmd) {
				return writeInit(path, env, planFromEnv(env), out)
			}
			// Asked before the questions, so none is asked in vain.
			if _, err := os.Stat(path); err == nil {
				return existsError(path)
			}
			ask := newPrompter(cmd.InOrStdin(), out)
			plan, err := askInit(ask, env)
			if err != nil {
				return err
			}
			if err := writeInit(path, env, plan, out); err != nil {
				return err
			}
			if !ask.yes("Probe each target once now, with piplon check?", true) {
				return nil
			}
			if _, err := fmt.Fprintln(out); err != nil {
				return err
			}
			return runCheck(cmd.Context(), checkOptions{config: path}, out)
		},
	}
	cmd.Flags().StringVarP(&path, "config", "c", defaultConfig, "path of the config file to write")
	return cmd
}

// writeInit writes the config of plan at path, which must not exist, and
// tells out what it wrote and what to run next. env is what was found.
func writeInit(path string, env initEnv, plan initPlan, out io.Writer) error {
	data, err := renderInit(plan)
	if err != nil {
		return err
	}
	// O_EXCL: the file is created here or not at all, never overwritten.
	// 0644: it holds variable names, not keys, and a container user must
	// read it when it is mounted.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644) //nolint:gosec // see above
	if errors.Is(err, fs.ErrExist) {
		return existsError(path)
	}
	if err != nil {
		return fmt.Errorf("init: %w", err)
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("init: %w", err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("init: %w", err)
	}
	_, err = io.WriteString(out, initMessage(path, env, plan))
	return err
}

func existsError(path string) error {
	return fmt.Errorf("%s exists: piplon init never overwrites a file; move it, or write another with -c", path)
}

// renderInit is the file for plan: every target, commented out unless the
// plan has it; OpenAI always, until piplon has a recording of it; a
// gateway only when the plan has one.
func renderInit(plan initPlan) ([]byte, error) {
	var b bytes.Buffer
	for _, part := range []struct {
		name string
		on   bool
	}{
		{"header", true},
		{"anthropic", plan.Anthropic},
		{"openrouter", plan.OpenRouter},
		{"bedrock", plan.Bedrock},
		{"gateway", plan.Gateway != nil},
		{"openai", false},
		{"footer", true},
	} {
		if part.name == "gateway" && !part.on {
			continue
		}
		var p bytes.Buffer
		if err := initTmpl.ExecuteTemplate(&p, part.name, plan); err != nil {
			return nil, fmt.Errorf("init: %w", err)
		}
		if !part.on {
			p = *bytes.NewBufferString(commentOut(p.String()))
		}
		b.Write(p.Bytes())
	}
	return b.Bytes(), nil
}

// commentOut prefixes every line of s with #.
func commentOut(s string) string {
	lines := strings.SplitAfter(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = "#" + l
		}
	}
	return strings.Join(lines, "")
}

// initMessage says what piplon init wrote for plan and what to run next.
// env is what was found, for the hints about what stayed commented out.
func initMessage(path string, env initEnv, plan initPlan) string {
	var b strings.Builder
	type row struct{ target, from string }
	var rows []row
	if plan.Anthropic {
		rows = append(rows, row{"anthropic-direct", "key from ANTHROPIC_API_KEY"})
	}
	if plan.OpenRouter {
		from := "key from OPENROUTER_API_KEY"
		if plan.Anthropic && plan.Compare {
			from += ", compared with anthropic-direct"
		}
		rows = append(rows, row{"openrouter", from})
	}
	if plan.Bedrock {
		rows = append(rows, row{"bedrock-" + plan.Region, "AWS credentials from the default chain"})
	}
	if g := plan.Gateway; g != nil {
		from := "key from " + g.KeyVar
		if g.Compare {
			from += ", compared with anthropic-direct"
		}
		rows = append(rows, row{"gateway", from})
	}
	if len(rows) == 0 {
		fmt.Fprintf(&b, "Wrote %s with every target commented out: no key found for any of them.\n", path)
		fmt.Fprintf(&b, "Set the variables of a target, then uncomment its lines in %s:\n", path)
		rows = []row{
			{"anthropic-direct", "ANTHROPIC_API_KEY"},
			{"openrouter", "OPENROUTER_API_KEY"},
			{"bedrock-eu-west-1", "AWS_PROFILE or AWS_ACCESS_KEY_ID, and AWS_REGION set to an EU region"},
		}
	} else {
		s := "s"
		if len(rows) == 1 {
			s = ""
		}
		fmt.Fprintf(&b, "Wrote %s with %d target%s:\n", path, len(rows), s)
	}
	for _, r := range rows {
		fmt.Fprintf(&b, "  %-20s %s\n", r.target, r.from)
	}
	if n := plan.Notify; n != nil {
		fmt.Fprintf(&b, "Alerts go to %s, its URL from %s.\n", n.Kind, n.Var)
	}
	switch {
	case env.AWS && env.Region == "" && !plan.Bedrock:
		b.WriteString("AWS credentials found, but no AWS_REGION: the Bedrock target stays commented out.\n")
	case env.AWS && !env.bedrock() && !plan.Bedrock:
		fmt.Fprintf(&b, "AWS credentials found, but %s is not an EU region: the Bedrock target, an EU inference profile, stays commented out.\n", env.Region)
	}
	if env.OpenAI {
		b.WriteString("OPENAI_API_KEY is set: its target stays commented out until piplon has a recording of OpenAI's API.\n")
	}
	flag := ""
	if path != defaultConfig {
		flag = " -c " + path
	}
	fmt.Fprintf(&b, "Next, probe each target once:\n  piplon check%s\nThen probe them on a schedule:\n  piplon run%s\n", flag, flag)
	return b.String()
}
