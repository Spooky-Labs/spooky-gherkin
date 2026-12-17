package parse

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	gherkin "github.com/cucumber/gherkin/go/v43"
	messages "github.com/cucumber/messages/go/v35"

	"github.com/spooky-labs/spooky-gherkin/markdown"
)

// The corpus is Cucumber's own conformance testdata at the pinned Gherkin
// tag, fetched by scripts/fetch-testdata.sh. Every Gherkin implementation is
// checked against it; these tests hold this module to the same files.
const corpus = "../testdata/gherkin"

func corpusFiles(t *testing.T, dir, pattern string) []string {
	t.Helper()
	tag, err := os.ReadFile(filepath.Join(corpus, ".tag"))
	if err != nil {
		t.Fatalf("Cucumber's testdata is missing: run scripts/fetch-testdata.sh (%v)", err)
	}
	if got := strings.TrimSpace(string(tag)); got != GherkinVersion {
		t.Fatalf("testdata is at %s but the Gherkin module is %s: run scripts/fetch-testdata.sh", got, GherkinVersion)
	}
	files, err := filepath.Glob(filepath.Join(corpus, "testdata", dir, pattern))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func syntaxOf(path string) Syntax {
	if strings.HasSuffix(path, ".feature.md") {
		return Markdown
	}
	return Gherkin
}

// uri is what Cucumber's acceptance runs name a file: its path from the
// implementation's directory.
func uri(path string) string {
	rel, _ := filepath.Rel(filepath.Join(corpus, "testdata"), path)
	return "../testdata/" + filepath.ToSlash(rel)
}

func TestCorpusSize(t *testing.T) {
	// Pinned so that a corpus change is noticed: re-count when moving the pin.
	for _, c := range []struct {
		dir, pattern string
		want         int
	}{{"good", "*.feature", 53}, {"good", "*.feature.md", 5}, {"bad", "*.feature", 12}, {"bad", "*.feature.md", 0}} {
		if got := len(corpusFiles(t, c.dir, c.pattern)); got != c.want {
			t.Errorf("testdata/%s/%s: %d files, want %d", c.dir, c.pattern, got, c.want)
		}
	}
}

func TestCorpusGood(t *testing.T) {
	files := append(corpusFiles(t, "good", "*.feature"), corpusFiles(t, "good", "*.feature.md")...)
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			source := read(t, path)
			result, err := Parse(source, Options{Syntax: syntaxOf(path), URI: uri(path)})
			if err != nil {
				t.Fatal(err)
			}
			if len(result.ParseErrors) > 0 {
				t.Fatalf("parse errors: %v", result.ParseErrors[0].Message)
			}
			// Cucumber gives the AST and the pickles ids from one sequence:
			// the AST takes the first, then the pickles.
			compare(t, path, path+".ast.ndjson", []*messages.Envelope{{GherkinDocument: result.GherkinDocument}})
			var pickles []*messages.Envelope
			for _, p := range result.Pickles {
				pickles = append(pickles, &messages.Envelope{Pickle: p})
			}
			compare(t, path, path+".pickles.ndjson", pickles)
		})
	}
}

func TestCorpusBad(t *testing.T) {
	for _, path := range corpusFiles(t, "bad", "*.feature") {
		t.Run(filepath.Base(path), func(t *testing.T) {
			result, err := Parse(read(t, path), Options{Syntax: syntaxOf(path), URI: uri(path)})
			if err != nil {
				t.Fatal(err)
			}
			if result.GherkinDocument != nil || len(result.Pickles) > 0 {
				t.Error("a document with parse errors has a GherkinDocument or pickles")
			}
			var envelopes []*messages.Envelope
			for _, e := range result.ParseErrors {
				envelopes = append(envelopes, &messages.Envelope{ParseError: e})
			}
			compare(t, path, path+".errors.ndjson", envelopes)
		})
	}
}

// TestCorpusTokens runs the parser with a builder that prints each token,
// as Cucumber's gherkin-generate-tokens does, and compares the .tokens files:
// the scanner for every document, and the Markdown matcher for .feature.md.
func TestCorpusTokens(t *testing.T) {
	files := append(corpusFiles(t, "good", "*.feature"), corpusFiles(t, "good", "*.feature.md")...)
	for _, path := range files {
		t.Run(filepath.Base(path), func(t *testing.T) {
			var matcher gherkin.Matcher = gherkin.NewMatcher(gherkin.DialectsBuiltin())
			if syntaxOf(path) == Markdown {
				m, err := markdown.NewMatcher(gherkin.DialectsBuiltin(), "en")
				if err != nil {
					t.Fatal(err)
				}
				matcher = m
			}
			var out bytes.Buffer
			parser := gherkin.NewParser(&tokenPrinter{&out})
			parser.StopAtFirstError(true)
			if err := parser.Parse(newScanner(read(t, path)), matcher); err != nil {
				t.Fatal(err)
			}
			want := read(t, path+".tokens")
			if got := out.String(); got != want {
				t.Errorf("tokens differ:\n%s", lineDiff(want, got))
			}
		})
	}
}

// compare checks envelopes against Cucumber's expected ndjson.
//
// For classic Gherkin the JSON must be identical, as Cucumber's own Go
// acceptance test requires (go/Makefile: jq --sort-keys, then diff). The
// expected Markdown output comes from Cucumber's JavaScript implementation,
// which leaves out empty fields that the Go message structs always write
// (such as "description": ""), so Markdown documents are compared after the
// expected JSON is read into the same Go message types.
func compare(t *testing.T, path, expected string, got []*messages.Envelope) {
	t.Helper()
	var want []string
	scanner := bufio.NewScanner(strings.NewReader(read(t, expected)))
	scanner.Buffer(nil, 1<<24)
	for scanner.Scan() {
		line := scanner.Text()
		if syntaxOf(path) == Markdown {
			var e messages.Envelope
			if err := json.Unmarshal([]byte(line), &e); err != nil {
				t.Fatal(err)
			}
			line = string(must(json.Marshal(&e)))
		}
		want = append(want, line)
	}
	if len(got) != len(want) {
		t.Fatalf("%s: %d messages, want %d", filepath.Base(expected), len(got), len(want))
	}
	for i := range want {
		var w, g any
		if err := json.Unmarshal([]byte(want[i]), &w); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(must(json.Marshal(got[i])), &g); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(w, g) {
			t.Errorf("%s message %d differs:\nwant %s\ngot  %s", filepath.Base(expected), i, want[i], must(json.Marshal(got[i])))
		}
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func lineDiff(want, got string) string {
	w, g := strings.Split(want, "\n"), strings.Split(got, "\n")
	var b strings.Builder
	for i := range max(len(w), len(g)) {
		var wl, gl string
		if i < len(w) {
			wl = w[i]
		}
		if i < len(g) {
			gl = g[i]
		}
		if wl != gl {
			fmt.Fprintf(&b, "line %d:\n  want %q\n  got  %q\n", i+1, wl, gl)
		}
	}
	return b.String()
}

// tokenPrinter is a gherkin.Builder that prints tokens in the format of
// Cucumber's go/gherkin-generate-tokens (FormatToken), MIT License,
// Copyright (c) 2017 Cucumber Ltd, Gaspar Nagy, Björn Rasmusson, Peter Sergeant, and contributors.
type tokenPrinter struct{ out *bytes.Buffer }

func (p *tokenPrinter) Build(token *gherkin.Token) (bool, error) {
	if token.IsEOF() {
		p.out.WriteString("EOF\n")
		return true, nil
	}
	var items []string
	for _, item := range token.Items {
		items = append(items, item.String())
	}
	keyword := token.Keyword
	if token.Keyword != "" && token.KeywordType == "" {
		keyword = "()" + token.Keyword
	} else if token.Keyword != "" {
		keyword = fmt.Sprintf("(%s)%s", token.KeywordType, token.Keyword)
	}
	text := token.Text
	if token.Type.Name() == "Empty" {
		text = ""
	}
	fmt.Fprintf(p.out, "(%d:%d)%s:%s/%s/%s\n", token.Location.Line, token.Location.Column,
		token.Type.Name(), keyword, text, strings.Join(items, ","))
	return true, nil
}
func (*tokenPrinter) StartRule(gherkin.RuleType) (bool, error) { return true, nil }
func (*tokenPrinter) EndRule(gherkin.RuleType) (bool, error)   { return true, nil }
func (*tokenPrinter) Reset()                                   {}
