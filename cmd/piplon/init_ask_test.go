package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/piplon-sh/piplon/internal/config"
)

// ask runs the questions with answers, one per line, and returns the plan
// and everything asked.
func ask(t *testing.T, env initEnv, answers ...string) (initPlan, string, error) {
	t.Helper()
	var out bytes.Buffer
	plan, err := askInit(newPrompter(strings.NewReader(strings.Join(answers, "\n")+"\n"), &out), env)
	return plan, out.String(), err
}

// Every path through the questions writes a file that parses, with no
// warning, and a target for each answer.
func TestInitQuestionsWriteAValidFileOnEveryPath(t *testing.T) {
	yn := func(b bool) string {
		if b {
			return "y"
		}
		return "n"
	}
	gateways := []struct{ url, model string }{{"", ""}, {"https://litellm.internal/v1", ""}, {"http://localhost:4000/v1", "gpt-4o-mini"}}
	paths := 0
	for providers := 1; providers < 8; providers++ {
		a, o, b := providers&1 != 0, providers&2 != 0, providers&4 != 0
		for _, compare := range []bool{true, false} {
			for _, g := range gateways {
				for _, gcompare := range []bool{true, false} {
					for _, notify := range []string{"none", "slack", "discord", "webhook"} {
						answers := []string{yn(a), yn(o), yn(b)}
						if b {
							answers = append(answers, "eu-central-1")
						}
						if a && o {
							answers = append(answers, yn(compare))
						}
						answers = append(answers, g.url)
						if g.url != "" {
							answers = append(answers, "", g.model)
							if a {
								answers = append(answers, yn(gcompare))
							}
						}
						answers = append(answers, notify)
						if notify != "none" {
							answers = append(answers, "")
						}
						name := fmt.Sprintf("%v", answers)
						plan, _, err := ask(t, initEnv{}, answers...)
						if err != nil {
							t.Fatalf("%s: %v", name, err)
						}
						data, err := renderInit(plan)
						if err != nil {
							t.Fatal(err)
						}
						cfg, err := config.Parse(data, setAll)
						if err != nil {
							t.Fatalf("%s: the file does not parse: %v\n%s", name, err, data)
						}
						if w := cfg.Warnings(); len(w) > 0 {
							t.Errorf("%s: warnings %v", name, w)
						}
						want := 0
						for _, on := range []bool{a, o, b, g.url != ""} {
							if on {
								want++
							}
						}
						if len(cfg.Targets) != want {
							t.Errorf("%s: %d targets, want %d", name, len(cfg.Targets), want)
						}
						paths++
					}
				}
			}
		}
	}
	if paths < 100 {
		t.Errorf("only %d paths tried", paths)
	}
}

func TestInitQuestionsGolden(t *testing.T) {
	env := initEnv{Anthropic: true, OpenRouter: true}
	// Keys found are chosen already: Enter keeps them.
	plan, asked, err := ask(t, env, "", "", "n", "", "https://litellm.internal/v1", "LITELLM_KEY", "", "", "slack", "")
	if err != nil {
		t.Fatal(err)
	}
	data, err := renderInit(plan)
	if err != nil {
		t.Fatal(err)
	}
	checkInitGolden(t, "init_asked.golden.txt", asked+initMessage(defaultConfig, env, plan))
	checkInitGolden(t, "init_asked.golden.yaml", string(data))
}

func TestInitQuestionsAskAgain(t *testing.T) {
	// No target, then a key value where a variable name goes, a URL with a
	// key in it, and a non-EU region: each is asked again.
	plan, asked, err := ask(t, initEnv{},
		"n", "n", "n", "", // no target at all
		"maybe", "n", "n", "y", "us-east-1", "eu-west-3",
		"https://user:sk-secret@gw.example/v1", "https://gw.example/v1", "sk-ant-not-a-var", "GW_KEY", "", "none")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Choose at least one target", "Answer y or n", "An EU region", "with no key in it", "Not the key itself"} {
		if !strings.Contains(asked, want) {
			t.Errorf("not said: %q\n%s", want, asked)
		}
	}
	if !plan.Bedrock || plan.Region != "eu-west-3" || plan.Gateway == nil || plan.Gateway.KeyVar != "GW_KEY" || plan.Gateway.URL != "https://gw.example/v1" {
		t.Errorf("plan: %+v %+v", plan, plan.Gateway)
	}
	data, _ := renderInit(plan)
	if strings.Contains(string(data), "sk-") || strings.Contains(string(data), "user:") {
		t.Errorf("a refused answer was written:\n%s", data)
	}
}

func TestInitQuestionsStopWhenTheInputEnds(t *testing.T) {
	if _, _, err := ask(t, initEnv{}, "y"); !errors.Is(err, errNoAnswer) {
		t.Errorf("got %v, want errNoAnswer", err)
	}
}
