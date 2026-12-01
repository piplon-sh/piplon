// Package docs_test checks that the documentation says what the code does.
package docs_test

import (
	"os"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/piplon-sh/piplon/internal/config"
)

// fields lists the YAML path of every leaf field of t: a struct is walked,
// a slice of structs adds [], a pointer is followed, anything else is a
// leaf.
func fields(t reflect.Type, prefix string) []string {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	var out []string
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		if name == "" || name == "-" || !f.IsExported() {
			continue
		}
		path := prefix + name
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		switch {
		case ft.Kind() == reflect.Slice && ft.Elem().Kind() == reflect.Struct:
			out = append(out, fields(ft.Elem(), path+"[].")...)
		case ft.Kind() == reflect.Struct && ft != reflect.TypeFor[time.Time]():
			out = append(out, fields(ft, path+".")...)
		default:
			out = append(out, path)
		}
	}
	return out
}

// row is one line of CONFIG.md's reference table.
type row struct {
	path, def string
}

// referenceRow matches a table line whose first cell is a backticked path.
var referenceRow = regexp.MustCompile("^\\| `([a-z0-9_.\\[\\]]+)` \\|([^|]*)\\|([^|]*)\\|")

func reference(t *testing.T) []row {
	t.Helper()
	data, err := os.ReadFile("CONFIG.md")
	if err != nil {
		t.Fatal(err)
	}
	_, after, ok := strings.Cut(string(data), "\n## Reference\n")
	if !ok {
		t.Fatal("CONFIG.md has no ## Reference section")
	}
	section, _, _ := strings.Cut(after, "\n## ")
	var rows []row
	for _, line := range strings.Split(section, "\n") {
		if m := referenceRow.FindStringSubmatch(line); m != nil {
			rows = append(rows, row{path: m[1], def: strings.TrimSpace(m[3])})
		}
	}
	return rows
}

// Every field of the config is in the reference, and every path of the
// reference is a field of the config: nothing forgotten, nothing invented.
func TestConfigReferenceCoversEveryField(t *testing.T) {
	code := fields(reflect.TypeFor[config.Config](), "")
	var doc []string
	for _, r := range reference(t) {
		doc = append(doc, r.path)
	}
	for _, p := range code {
		if !slices.Contains(doc, p) {
			t.Errorf("CONFIG.md does not document %s", p)
		}
	}
	for _, p := range doc {
		if !slices.Contains(code, p) {
			t.Errorf("CONFIG.md documents %s, which is not a config field", p)
		}
	}
	sorted := slices.Clone(doc)
	sort.Strings(sorted)
	if dup := slices.Compact(sorted); len(dup) != len(doc) {
		t.Errorf("CONFIG.md documents a field twice")
	}
}

// minimal is the smallest valid config: one free local target and nothing
// else, so every other field keeps its default.
const minimal = "targets:\n  - name: local\n    format: ollama\n    model: llama3.2\n"

// A default written as one backticked value is the value config.Parse gives
// a config that does not set the field; any other default is prose, such
// as one that depends on the format, and is left to the reader.
func TestConfigReferenceDefaults(t *testing.T) {
	cfg, err := config.Parse([]byte(minimal), func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	literal := regexp.MustCompile("^`([^`]*)`$")
	checked := 0
	for _, r := range reference(t) {
		m := literal.FindStringSubmatch(r.def)
		if m == nil {
			continue
		}
		v, ok := valueAt(reflect.ValueOf(cfg).Elem(), r.path)
		if !ok {
			t.Errorf("%s: no value to check its default against", r.path)
			continue
		}
		if got := render(v); got != m[1] {
			t.Errorf("%s: CONFIG.md says the default is %q, config.Parse gives %q", r.path, m[1], got)
		}
		checked++
	}
	if checked == 0 {
		t.Error("no default was checked")
	}
}

// valueAt follows path into v; a [] step looks into the first element.
func valueAt(v reflect.Value, path string) (reflect.Value, bool) {
	for _, step := range strings.Split(path, ".") {
		name, list := strings.CutSuffix(step, "[]")
		for v.Kind() == reflect.Pointer {
			if v.IsNil() {
				return reflect.Value{}, false
			}
			v = v.Elem()
		}
		found := false
		for i := range v.NumField() {
			if tag, _, _ := strings.Cut(v.Type().Field(i).Tag.Get("yaml"), ","); tag == name {
				v, found = v.Field(i), true
				break
			}
		}
		if !found {
			return reflect.Value{}, false
		}
		if list {
			if v.Len() == 0 {
				return reflect.Value{}, false
			}
			v = v.Index(0)
		}
	}
	for v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	return v, true
}

// render writes a value as CONFIG.md writes a default.
func render(v reflect.Value) string {
	switch x := v.Interface().(type) {
	case time.Duration:
		return short(x)
	case config.Duration:
		return x.String()
	case float64:
		return strconv.FormatFloat(x, 'f', 2, 64)
	case bool:
		return strconv.FormatBool(x)
	case config.Secret:
		return x.Reveal()
	}
	if v.Kind() == reflect.Int {
		return strconv.Itoa(int(v.Int()))
	}
	return v.String()
}

// short is a duration without its zero units: 5m, 30s, 1h.
func short(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// Every yaml block of CONFIG.md is a config piplon accepts, every ${VAR}
// set.
func TestConfigExamplesParse(t *testing.T) {
	data, err := os.ReadFile("CONFIG.md")
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```yaml\n(.*?)```").FindAllStringSubmatch(string(data), -1)
	if len(blocks) == 0 {
		t.Fatal("CONFIG.md has no yaml example")
	}
	lookup := func(string) (string, bool) { return "https://example.invalid/value", true }
	for i, b := range blocks {
		if _, err := config.Parse([]byte(b[1]), lookup); err != nil {
			t.Errorf("example %d does not parse: %v\n%s", i+1, err, b[1])
		}
	}
}
