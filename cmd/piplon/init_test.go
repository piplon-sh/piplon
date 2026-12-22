package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/piplon-sh/piplon/internal/config"
	"github.com/piplon-sh/piplon/internal/probe"
	"github.com/piplon-sh/piplon/internal/store"
)

// pkgDir is this package's directory, read before any test changes the
// working directory.
var pkgDir = func() string {
	wd, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	return wd
}()

// setAll looks up every variable as set, as a user who defined them would.
func setAll(string) (string, bool) { return "https://example.com/x", true }

// envOf looks up the variables of vars only.
func envOf(vars map[string]string) func(string) (string, bool) {
	return func(name string) (string, bool) {
		v, ok := vars[name]
		return v, ok && v != ""
	}
}

var initCases = []struct {
	name    string
	env     map[string]string
	targets []string // nil: every target commented out
}{
	{"none", nil, nil},
	{"anthropic", map[string]string{"ANTHROPIC_API_KEY": "k"}, []string{"anthropic-direct"}},
	{"openrouter", map[string]string{"OPENROUTER_API_KEY": "k"}, []string{"openrouter"}},
	{"compared", map[string]string{"ANTHROPIC_API_KEY": "k", "OPENROUTER_API_KEY": "k"}, []string{"anthropic-direct", "openrouter"}},
	{"bedrock", map[string]string{"AWS_PROFILE": "p", "AWS_REGION": "eu-central-1"}, []string{"bedrock-eu-central-1"}},
	{"bedrock_default_region", map[string]string{"AWS_ACCESS_KEY_ID": "a", "AWS_DEFAULT_REGION": "eu-west-1"}, []string{"bedrock-eu-west-1"}},
	{"bedrock_no_region", map[string]string{"AWS_PROFILE": "p"}, nil},
	{"bedrock_us_region", map[string]string{"AWS_PROFILE": "p", "AWS_REGION": "us-east-1"}, nil},
	{"openai", map[string]string{"OPENAI_API_KEY": "k"}, nil},
	{"all", map[string]string{"ANTHROPIC_API_KEY": "k", "OPENROUTER_API_KEY": "k", "OPENAI_API_KEY": "k",
		"AWS_PROFILE": "p", "AWS_REGION": "eu-west-1"}, []string{"anthropic-direct", "openrouter", "bedrock-eu-west-1"}},
}

// writeInitFile runs piplon init's writer for env in a fresh working
// directory and returns ./piplon.yaml and what it printed.
func writeInitFile(t *testing.T, env func(string) (string, bool)) (file, out string) {
	t.Helper()
	t.Chdir(t.TempDir())
	var buf bytes.Buffer
	e := detect(env)
	if err := writeInit(defaultConfig, e, planFromEnv(e), &buf); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(defaultConfig)
	if err != nil {
		t.Fatal(err)
	}
	return string(data), buf.String()
}

// The file and the message, for each set of variables found; the file
// parses, with the targets expected.
func TestInitGolden(t *testing.T) {
	for _, tc := range initCases {
		t.Run(tc.name, func(t *testing.T) {
			file, out := writeInitFile(t, envOf(tc.env))
			checkInitGolden(t, "init_"+tc.name+".golden.yaml", file)
			checkInitGolden(t, "init_"+tc.name+".golden.txt", out)
			cfg, err := config.Parse([]byte(file), setAll)
			if tc.targets == nil {
				if err == nil || !strings.Contains(err.Error(), "targets") {
					t.Fatalf("a file with every target commented out parsed, or failed elsewhere: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, tg := range cfg.Targets {
				names = append(names, tg.Name)
			}
			if !slices.Equal(names, tc.targets) {
				t.Errorf("targets %v, want %v", names, tc.targets)
			}
			if w := cfg.Warnings(); len(w) > 0 {
				t.Errorf("the written config draws warnings: %v", w)
			}
		})
	}
}

func checkInitGolden(t *testing.T, file, got string) {
	t.Helper()
	path := filepath.Join(pkgDir, "testdata", file)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path) //nolint:gosec // a fixed test file
	if err != nil {
		t.Fatalf("%v (run go test -update once to create it)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs (run with -update to accept):\n%s", path, got)
	}
}

// The file names the variables, never their values: not in the file, not
// in what piplon init prints.
func TestInitNeverWritesAValue(t *testing.T) {
	env := map[string]string{"AWS_REGION": "eu-west-1"}
	for _, v := range append([]string{"ANTHROPIC_API_KEY", "OPENROUTER_API_KEY", "OPENAI_API_KEY"}, awsCredentialVars...) {
		env[v] = "SENTINEL-" + v
	}
	file, out := writeInitFile(t, envOf(env))
	for _, s := range []string{file, out} {
		if strings.Contains(s, "SENTINEL") {
			t.Errorf("a value was written:\n%s", s)
		}
	}
	for _, v := range []string{"${ANTHROPIC_API_KEY}", "${OPENROUTER_API_KEY}"} {
		if !strings.Contains(file, v) {
			t.Errorf("the file does not name %s", v)
		}
	}
}

// An existing file is never touched, and piplon init says so.
func TestInitKeepsAnExistingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "piplon.yaml")
	mine := []byte("# mine\ntargets: []\n")
	if err := os.WriteFile(path, mine, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := execute(t, "init", "-c", path)
	if code := exitCode(err); code != 1 || !strings.Contains(err.Error(), "piplon init never overwrites a file") {
		t.Fatalf("exit %d, %v", code, err)
	}
	got, err := os.ReadFile(path) //nolint:gosec // written by the test above
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, mine) {
		t.Errorf("the file changed:\n%s", got)
	}
}

// piplon init writes ./piplon.yaml by default, from the process
// environment, and piplon run can load it.
func TestInitCommand(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, v := range append([]string{"OPENROUTER_API_KEY", "OPENAI_API_KEY", "AWS_REGION", "AWS_DEFAULT_REGION"}, awsCredentialVars...) {
		t.Setenv(v, "")
	}
	t.Setenv("ANTHROPIC_API_KEY", "k")
	out, err := execute(t, "init")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Wrote piplon.yaml with 1 target") || !strings.Contains(out, "  piplon check\n") {
		t.Errorf("unexpected output:\n%s", out)
	}
	if _, err := loadConfig(defaultConfig, nil); err != nil {
		t.Errorf("the written file does not load: %v", err)
	}
}

// With -c, the next commands name the file.
func TestInitOtherPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "probes.yaml")
	var buf bytes.Buffer
	e := detect(envOf(map[string]string{"ANTHROPIC_API_KEY": "k"}))
	if err := writeInit(path, e, planFromEnv(e), &buf); err != nil {
		t.Fatal(err)
	}
	if want := "  piplon check -c " + path + "\n"; !strings.Contains(buf.String(), want) {
		t.Errorf("no %q in:\n%s", want, buf.String())
	}
}

// Each target commented out works once uncommented, with its variables set.
func TestInitCommentedTargetsWork(t *testing.T) {
	file, _ := writeInitFile(t, envOf(nil))
	// Config commented out starts with "#" then two spaces or a field;
	// prose comments with "# " then a word.
	commented := regexp.MustCompile(`^#(  |[a-z])`)
	var lines []string
	for _, l := range strings.Split(file, "\n") {
		if commented.MatchString(l) {
			l = l[1:]
		}
		lines = append(lines, l)
	}
	cfg, err := config.Parse([]byte(strings.Join(lines, "\n")), setAll)
	if err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(lines, "\n"))
	}
	var names []string
	for _, tg := range cfg.Targets {
		names = append(names, tg.Name)
	}
	if want := []string{"anthropic-direct", "openrouter", "bedrock-eu-west-1", "openai-direct"}; !slices.Equal(names, want) {
		t.Errorf("targets %v, want %v", names, want)
	}
}

// The targets piplon init writes are the ones piplon has recordings of: the
// same as examples/piplon.yaml where the example has them, and each model
// named in its recordings.
func TestInitMatchesTheExampleAndTheRecordings(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(pkgDir, "../../examples/piplon.yaml")) //nolint:gosec // a fixed file
	if err != nil {
		t.Fatal(err)
	}
	example, err := config.Parse(data, setAll)
	if err != nil {
		t.Fatal(err)
	}
	all := initCases[len(initCases)-1]
	file, _ := writeInitFile(t, envOf(all.env))
	cfg, err := config.Parse([]byte(file), setAll)
	if err != nil {
		t.Fatal(err)
	}
	byName := func(c *config.Config, name string) config.Target {
		for _, tg := range c.Targets {
			if tg.Name == name {
				return tg
			}
		}
		t.Fatalf("no target %s", name)
		return config.Target{}
	}
	a, ea := byName(cfg, "anthropic-direct"), byName(example, "anthropic-direct")
	if a.Format != ea.Format || a.URL != ea.URL || a.Model != ea.Model || *a.Price != *ea.Price {
		t.Errorf("anthropic-direct differs from examples/piplon.yaml:\n%+v\n%+v", a, ea)
	}
	b, eb := byName(cfg, "bedrock-eu-west-1"), byName(example, "bedrock-eu-west-1")
	if b.Model != eb.Model || b.Interval != eb.Interval || *b.Price != *eb.Price {
		t.Errorf("bedrock-eu-west-1 differs from examples/piplon.yaml:\n%+v\n%+v", b, eb)
	}
	for dir, model := range map[string]string{
		"anthropic":  a.Model,
		"openrouter": byName(cfg, "openrouter").Model,
		"bedrock":    b.Model,
	} {
		readme, err := os.ReadFile(filepath.Join(pkgDir, "../../internal/probe/testdata", dir, "README.md")) //nolint:gosec // fixed test files
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(readme), "`"+model+"`") {
			t.Errorf("%s: model %s has no recording in internal/probe/testdata/%s", dir, model, dir)
		}
	}
}

// The OpenRouter price piplon init writes is not taken on trust: priced by
// piplon, the token counts of each recorded turn cost what OpenRouter
// charged for it (usage.cost).
func TestInitOpenRouterPriceMatchesTheRecording(t *testing.T) {
	file, _ := writeInitFile(t, envOf(map[string]string{"OPENROUTER_API_KEY": "k"}))
	cfg, err := config.Parse([]byte(file), setAll)
	if err != nil {
		t.Fatal(err)
	}
	price := *cfg.Targets[0].Price
	if price == config.DefaultPrice {
		t.Fatal("the openrouter target has no price block")
	}
	for turn := 1; turn <= 3; turn++ {
		path := filepath.Join(pkgDir, "../../internal/probe/testdata/openrouter/recorded", fmt.Sprintf("turn%d.sse", turn))
		data, err := os.ReadFile(path) //nolint:gosec // fixed test files
		if err != nil {
			t.Fatal(err)
		}
		u := recordedUsage(t, data)
		in := u.PromptTokens - u.Details.CachedTokens - u.Details.CacheWriteTokens
		got := probe.SamplesCost(price, []store.Sample{{InputTokens: in, OutputTokens: u.CompletionTokens,
			CacheReadTokens: u.Details.CachedTokens, CacheWriteTokens: u.Details.CacheWriteTokens}})
		if math.Abs(got-u.Cost) > 1e-12 {
			t.Errorf("turn %d: priced at %.10f, OpenRouter charged %.10f", turn, got, u.Cost)
		}
	}
}

// usage is the part of an OpenRouter usage object the price check needs.
type usage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	Cost             float64 `json:"cost"`
	Details          struct {
		CachedTokens     int `json:"cached_tokens"`
		CacheWriteTokens int `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
}

// recordedUsage is the usage object of a recorded stream.
func recordedUsage(t *testing.T, sse []byte) usage {
	t.Helper()
	for _, line := range strings.Split(string(sse), "\n") {
		var chunk struct {
			Usage *usage `json:"usage"`
		}
		data, ok := strings.CutPrefix(line, "data: ")
		if !ok || json.Unmarshal([]byte(data), &chunk) != nil || chunk.Usage == nil || chunk.Usage.Cost == 0 {
			continue
		}
		return *chunk.Usage
	}
	t.Fatal("no usage with a cost in the recording")
	return usage{}
}
