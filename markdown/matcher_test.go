package markdown_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	messages "github.com/cucumber/messages/go/v35"

	"github.com/spooky-labs/spooky-gherkin/parse"
)

// TestMatchesJavaScript parses each testdata/*.feature.md with the Go port
// and compares every message with the .ndjson that Cucumber's JavaScript
// implementation wrote for it (testdata/generate.mjs). The files cover the
// rules of MARKDOWN_WITH_GHERKIN.md that Cucumber's own corpus does not:
// table indentation, backtick tags, fence lengths, bullets, heading levels,
// no language header, CRLF line ends and parse errors.
func TestMatchesJavaScript(t *testing.T) {
	files, err := filepath.Glob("testdata/*.feature.md")
	if err != nil || len(files) < 8 {
		t.Fatalf("fixtures: %v %v", files, err)
	}
	language := regexp.MustCompile(`\.([a-z-]+)\.feature\.md$`)
	for _, path := range files {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			lang := "en"
			if m := language.FindStringSubmatch(name); m != nil {
				lang = m[1]
			}
			source, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			result, err := parse.Parse(string(source), parse.Options{Syntax: parse.Markdown, URI: name, Language: lang})
			if err != nil {
				t.Fatal(err)
			}
			var got []*messages.Envelope
			if result.GherkinDocument != nil {
				got = append(got, &messages.Envelope{GherkinDocument: result.GherkinDocument})
			}
			for _, p := range result.Pickles {
				got = append(got, &messages.Envelope{Pickle: p})
			}
			for _, e := range result.ParseErrors {
				got = append(got, &messages.Envelope{ParseError: e})
			}
			want := expected(t, path+".ndjson")
			if len(got) != len(want) {
				t.Fatalf("%d messages, want %d", len(got), len(want))
			}
			for i := range want {
				g := normal(t, got[i])
				if !reflect.DeepEqual(want[i], g) {
					t.Errorf("message %d differs:\nwant %s\ngot  %s", i, mustJSON(want[i]), mustJSON(g))
				}
			}
		})
	}
}

// expected reads the JavaScript messages into the Go message types and back,
// so that fields JavaScript leaves out when empty compare equal to the empty
// values the Go structs write.
func expected(t *testing.T, path string) []any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []any
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1<<24)
	for s.Scan() {
		if strings.TrimSpace(s.Text()) == "" {
			continue
		}
		var e messages.Envelope
		if err := json.Unmarshal(s.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		out = append(out, normal(t, &e))
	}
	return out
}

func normal(t *testing.T, e *messages.Envelope) any {
	t.Helper()
	b, err := json.Marshal(e)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
