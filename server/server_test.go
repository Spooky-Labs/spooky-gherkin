package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/spooky-labs/spooky-gherkin/parse"
	"github.com/spooky-labs/spooky-gherkin/server"
)

// dial serves a new server over the real HTTP handler and connects the
// SDK's client to it, at protocol version (the latest when empty).
func dial(o server.Options, version string) (*mcp.ClientSession, func(), error) {
	h, err := server.Handler(server.New(o), server.HTTPOptions{})
	if err != nil {
		return nil, nil, err
	}
	ts := httptest.NewServer(h)
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil)
	cs, err := client.Connect(context.Background(), &mcp.StreamableClientTransport{Endpoint: ts.URL + server.Path}, &mcp.ClientSessionOptions{ProtocolVersion: version})
	if err != nil {
		ts.Close()
		return nil, nil, err
	}
	return cs, func() { _ = cs.Close(); ts.Close() }, nil
}

func connect(t *testing.T, o server.Options, version string) *mcp.ClientSession {
	t.Helper()
	cs, stop, err := dial(o, version)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	return cs
}

// shared is the session most tests use: a server with no rate limit.
var shared *mcp.ClientSession

func TestMain(m *testing.M) {
	cs, stop, err := dial(server.Options{}, "")
	if err != nil {
		panic(err)
	}
	shared = cs
	code := m.Run()
	stop()
	os.Exit(code)
}

func session(*testing.T) *mcp.ClientSession { return shared }

// call calls a tool and returns its result, with structured content as JSON
// decoded into a map.
func call(t *testing.T, name string, args map[string]any) (*mcp.CallToolResult, map[string]any) {
	t.Helper()
	res, err := session(t).CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	var out map[string]any
	if res.StructuredContent != nil {
		b, _ := json.Marshal(res.StructuredContent)
		_ = json.Unmarshal(b, &out)
	}
	return res, out
}

func text(res *mcp.CallToolResult) string {
	if len(res.Content) == 0 {
		return ""
	}
	if c, ok := res.Content[0].(*mcp.TextContent); ok {
		return c.Text
	}
	return ""
}

// path reads a value out of decoded JSON: keys and indexes.
func path(v any, keys ...any) any {
	for _, k := range keys {
		switch k := k.(type) {
		case string:
			m, _ := v.(map[string]any)
			v = m[k]
		case int:
			a, _ := v.([]any)
			if k >= len(a) {
				return nil
			}
			v = a[k]
		}
	}
	return v
}

const good = `Feature: Guess the word

  Scenario: Maker starts a game
    Given the Maker has started a game
    When the Maker starts a game
    Then the Maker waits for a Breaker to join
`

func TestToolsList(t *testing.T) {
	res, err := session(t).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		// The specification: names of 1-128 characters from A-Z, a-z, 0-9, _, - and .
		if !regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`).MatchString(tool.Name) {
			t.Errorf("tool name %q", tool.Name)
		}
		if tool.Title == "" || tool.Description == "" || tool.OutputSchema == nil {
			t.Errorf("%s: title, description and output schema are required here", tool.Name)
		}
		a := tool.Annotations
		if a == nil || !a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint || !a.IdempotentHint || a.OpenWorldHint == nil || *a.OpenWorldHint {
			t.Errorf("%s: annotations %+v", tool.Name, a)
		}
		in, _ := json.Marshal(tool.InputSchema)
		var schema map[string]any
		_ = json.Unmarshal(in, &schema)
		if schema["type"] != "object" || schema["additionalProperties"] != false {
			t.Errorf("%s: input schema is not a closed object: %s", tool.Name, in)
		}
	}
	want := []string{"gherkin_compile", "gherkin_extract_markdown", "gherkin_languages", "gherkin_parse", "gherkin_validate"}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("tools %v, want %v", names, want)
	}
}

func TestParse(t *testing.T) {
	res, out := call(t, "gherkin_parse", map[string]any{"source": "Feature: x\n  Scenario: y\n    Given a\n    not a step\n"})
	if res.IsError || len(path(out, "parseErrors").([]any)) != 1 || out["gherkinDocument"] != nil {
		t.Errorf("parse errors are data, not a tool error: %v %v", res.IsError, out)
	}
	// The specification: structured content SHOULD also be returned as JSON text.
	res, out = call(t, "gherkin_parse", map[string]any{"source": good})
	var fromText map[string]any
	if err := json.Unmarshal([]byte(text(res)), &fromText); err != nil || fmt.Sprint(fromText) != fmt.Sprint(out) {
		t.Errorf("text content is not the structured content: %v", err)
	}
	if path(out, "gherkinDocument", "feature", "name") != "Guess the word" || path(out, "gherkinDocument", "uri") != "document.feature" {
		t.Errorf("document: %v", out)
	}
	_, out = call(t, "gherkin_parse", map[string]any{"source": "Fonctionnalité: f\n  Scénario: s\n    Soit a\n", "default_language": "fr"})
	if len(path(out, "parseErrors").([]any)) != 0 {
		t.Errorf("default_language fr: %v", out)
	}
	_, out = call(t, "gherkin_parse", map[string]any{"source": "# Feature: md\n\n## Scenario: s\n\n* Given a\n", "syntax": "markdown"})
	if path(out, "gherkinDocument", "feature", "name") != "md" || path(out, "gherkinDocument", "uri") != "document.feature.md" {
		t.Errorf("markdown: %v", out)
	}
}

func TestInvalidArguments(t *testing.T) {
	for _, args := range []map[string]any{
		{"source": good, "default_language": "klingon"},
		{"source": good, "sauce": 1},
		{"source": good, "syntax": "yaml"},
		{"source": strings.Repeat("x", parse.MaxSourceBytes+1)},
		{},
	} {
		res, err := session(t).CallTool(context.Background(), &mcp.CallToolParams{Name: "gherkin_parse", Arguments: args})
		if err == nil && !res.IsError {
			t.Errorf("%v was accepted", strings.Join(slices.Sorted(func(yield func(string) bool) {
				for k := range args {
					if !yield(k) {
						return
					}
				}
			}), ","))
		}
	}
}

const outline = `@feature
Feature: Eat

  @outline
  Scenario Outline: eating
    Given there are <start> cucumbers
    When I eat <eat> cucumbers
    Then I should have <left> cucumbers

    @small
    Examples:
      | start | eat | left |
      |    12 |   5 |    7 |

    @large
    Examples:
      | start | eat | left |
      |    20 |   5 |   15 |
`

func TestCompile(t *testing.T) {
	_, out := call(t, "gherkin_compile", map[string]any{"source": outline})
	pickles := path(out, "pickles").([]any)
	if len(pickles) != 2 || path(pickles, 1, "steps", 2, "text") != "I should have 15 cucumbers" {
		t.Errorf("pickles: %v", pickles)
	}
	var tags []any
	for _, tag := range path(pickles, 0, "tags").([]any) {
		tags = append(tags, path(tag, "name"))
	}
	if fmt.Sprint(tags) != "[@feature @outline @small]" {
		t.Errorf("tags %v", tags)
	}
	_, out = call(t, "gherkin_compile", map[string]any{"source": outline, "tag_expression": "@feature and not (@small or @medium)"})
	if p := path(out, "pickles").([]any); len(p) != 1 || path(p, 0, "tags", 2, "name") != "@large" {
		t.Errorf("tag expression: %v", p)
	}
	res, _ := call(t, "gherkin_compile", map[string]any{"source": outline, "tag_expression": "@a and"})
	if !res.IsError || !strings.HasPrefix(text(res), "tag_expression is not a valid Cucumber tag expression") {
		t.Errorf("invalid tag expression: %v %q", res.IsError, text(res))
	}
}

type problem struct {
	Rule, Severity, Message, Source string
	Line, Column                    int
	Block                           *int
}

func validate(t *testing.T, source string, extra map[string]any) (map[string]any, []problem, []string) {
	t.Helper()
	args := map[string]any{"source": source}
	for k, v := range extra {
		args[k] = v
	}
	res, out := call(t, "gherkin_validate", args)
	if res.IsError {
		t.Fatalf("gherkin_validate: %s", text(res))
	}
	var problems []problem
	b, _ := json.Marshal(out["problems"])
	_ = json.Unmarshal(b, &problems)
	var rules []string
	for _, p := range problems {
		rules = append(rules, fmt.Sprintf("%s:%s@%d", p.Severity, p.Rule, p.Line))
	}
	return out, problems, rules
}

func TestValidateReference(t *testing.T) {
	out, _, rules := validate(t, good, nil)
	if out["valid"] != true || len(rules) != 0 || out["documents"] != 1.0 {
		t.Errorf("good: %v %v", out, rules)
	}
	for _, c := range []struct {
		source string
		want   []string
	}{
		{"Feature: f\n  Scenario Outline: o\n    Given a <x>\n    When b\n    Then c\n", []string{"error:scenario-outline-without-examples@2"}},
		{"Feature: f\n  Scenario Outline: o\n    Given a <x>\n    When <y>\n    Then c\n    Examples:\n      | x |\n", []string{"warning:placeholder-without-column@4", "warning:examples-without-rows@6"}},
		{"Feature: f\n  Background:\n    When a\n    Given b\n    Given c\n    Given d\n    Given e\n\n  Scenario: s\n    Given x\n    When y\n    Then z\n", []string{"warning:background-too-long@2", "warning:background-step-not-given@3"}},
		{"Feature: f\n  Scenario: one\n    And a\n    When b\n    Then there is money\n\n  Scenario: two\n    Given there is money\n", []string{"warning:first-step-conjunction@3", "warning:example-step-count@7", "warning:same-text-different-keyword@8"}},
		{"Feature: f\n  Rule: r\n", []string{"warning:rule-without-scenarios@2"}},
		{"Feature: f\n  Background:\n\n  Scenario: s\n    Given x\n    When y\n    Then z\n", []string{"warning:background-without-steps@2"}},
		{"# hi\n# language: fr\nFonctionnalité: f\n", []string{"warning:language-header-position@2"}},
		{"", []string{"warning:no-feature@1"}},
	} {
		_, problems, rules := validate(t, c.source, nil)
		if !slices.Equal(rules, c.want) {
			t.Errorf("%q:\n got  %v\n want %v", c.source, rules, c.want)
		}
		for _, p := range problems {
			if !strings.HasPrefix(p.Source, "https://cucumber.io/docs/gherkin/reference/#") {
				t.Errorf("%s cites %q", p.Rule, p.Source)
			}
		}
	}
	out, problems, _ := validate(t, "Feature: f\n  Background:\n    Given a\n  Background:\n", nil)
	if out["valid"] != false || problems[0].Rule != "parse-error" || problems[0].Line != 4 || problems[0].Column != 3 {
		t.Errorf("parse error: %v", problems)
	}
}

const prd = "# Shop\n" + // 1
	"\n" + // 2
	"Prose about the product, with a code sample that is not Gherkin:\n" + // 3
	"\n" + // 4
	"```ts\n" + // 5
	"const x = 1\n" + // 6
	"```\n" + // 7
	"\n" + // 8
	"## Stories\n" + // 9
	"\n" + // 10
	"```gherkin\n" + // 11
	"@story:catalog @repo:web\n" + // 12
	"Feature: Browse the catalog\n" + // 13
	"  As a shopper I want to see every product.\n" + // 14
	"\n" + // 15
	"  Scenario: Product card has an image\n" + // 16
	"    Given a product with a photo\n" + // 17
	"    When I open the catalog\n" + // 18
	"    Then I see the photo\n" + // 19
	"```\n" + // 20
	"\n" + // 21
	"- A list item holding a story:\n" + // 22
	"\n" + // 23
	"  ~~~Gherkin\n" + // 24
	"  @story:catalog @repo:mobile\n" + // 25
	"  Feature: Check out\n" + // 26
	"  ~~~\n" // 27

func TestValidateMarkdownCodeBlocks(t *testing.T) {
	out, _, rules := validate(t, prd, map[string]any{"syntax": "markdown_code_blocks"})
	if out["documents"] != 2.0 || out["valid"] != true || len(rules) != 0 {
		t.Errorf("blocks: %v %v", out, rules)
	}
	out, problems, _ := validate(t, prd, map[string]any{"syntax": "markdown_code_blocks", "policy": map[string]any{
		"required_tag_prefixes": []string{"@story:", "@repo:", "@priority:"},
		"unique_tag_prefixes":   []string{"@story:"},
		"allowed_tag_values":    map[string][]string{"@repo:": {"web", "api"}},
		"require_scenarios":     true,
	}})
	var got []string
	for _, p := range problems {
		if p.Source != "policy" || p.Severity != "error" || p.Block == nil {
			t.Errorf("policy problem %+v", p)
			continue
		}
		got = append(got, fmt.Sprintf("%d %d %s", *p.Block, p.Line, p.Message))
	}
	want := []string{
		`0 13 "Feature: Browse the catalog" has no tag starting with @priority:.`,
		`1 25 @story:catalog is already used at line 12.`,
		`1 25 @repo:mobile: "mobile" is not one of web, api.`,
		`1 26 "Feature: Check out" has no tag starting with @priority:.`,
		`1 26 "Feature: Check out" has no Scenario.`,
	}
	if out["valid"] != false || !slices.Equal(got, want) {
		t.Errorf("policy:\n got  %q\n want %q", got, want)
	}
	_, _, rules = validate(t, "# Nothing here\n", map[string]any{"syntax": "markdown_code_blocks"})
	if !slices.Equal(rules, []string{"error:no-gherkin-code-blocks@1"}) {
		t.Errorf("no blocks: %v", rules)
	}
}

func TestExtractMarkdown(t *testing.T) {
	_, out := call(t, "gherkin_extract_markdown", map[string]any{"markdown": prd})
	blocks := path(out, "blocks").([]any)
	var got []string
	for _, b := range blocks {
		got = append(got, fmt.Sprint(path(b, "index"), " ", path(b, "fenceLine"), " ", path(b, "gherkinDocument", "feature", "name")))
	}
	if !slices.Equal(got, []string{"0 11 Browse the catalog", "1 24 Check out"}) {
		t.Errorf("blocks %v", got)
	}
	// The Feature is on line 2 of the second block: line 26 of the Markdown.
	line := path(blocks, 1, "gherkinDocument", "feature", "location", "line").(float64) + path(blocks, 1, "lineOffset").(float64)
	if line != 26 {
		t.Errorf("Feature line %v, want 26", line)
	}
}

func TestLanguages(t *testing.T) {
	_, out := call(t, "gherkin_languages", nil)
	all := path(out, "languages").([]any)
	if len(all) != len(parse.LanguageCodes()) || len(all) < 70 || path(all, 0, "keywords") != nil {
		t.Errorf("%d languages", len(all))
	}
	_, out = call(t, "gherkin_languages", map[string]any{"language": "fr"})
	if fmt.Sprint(path(out, "languages", 0, "native")) != "français" || path(out, "languages", 0, "keywords", "given", 0) != "* " {
		t.Errorf("fr: %v", out)
	}
}

func TestRateLimit(t *testing.T) {
	cs := connect(t, server.Options{CallsPerMinute: 2}, "")
	for i := range 3 {
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "gherkin_languages", Arguments: map[string]any{}})
		if err != nil {
			t.Fatal(err)
		}
		if i < 2 && res.IsError {
			t.Fatalf("call %d refused", i)
		}
		if i == 2 && (!res.IsError || text(res) != "rate limit exceeded: this server accepts 2 tool calls a minute; retry in 30 s") {
			t.Errorf("third call: %v %q", res.IsError, text(res))
		}
	}
}

func TestDiscoverReportsGherkinVersion(t *testing.T) {
	cs := session(t)
	res := cs.InitializeResult()
	if res == nil || res.ServerInfo == nil || res.ServerInfo.Name != "spooky-gherkin" {
		t.Fatalf("server info %+v", res)
	}
	if !strings.Contains(res.Instructions, "Gherkin "+parse.GherkinVersion+" (github.com/cucumber/gherkin/go/v43)") {
		t.Errorf("instructions do not name the Gherkin version: %q", res.Instructions)
	}
	if res.Capabilities.Tools == nil || res.Capabilities.Tools.ListChanged || res.Capabilities.Logging != nil || res.Capabilities.Prompts != nil || res.Capabilities.Resources != nil {
		t.Errorf("capabilities %+v", res.Capabilities)
	}
}

func TestLegacyClients(t *testing.T) {
	for _, version := range []string{"2025-11-25", "2025-06-18", "2025-03-26"} {
		cs := connect(t, server.Options{}, version)
		res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "gherkin_parse", Arguments: map[string]any{"source": good}})
		if err != nil || res.IsError {
			t.Errorf("%s: %v %v", version, err, res)
		}
	}
}
