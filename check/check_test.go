package check_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	messages "github.com/cucumber/messages/go/v35"

	"github.com/spooky-labs/spooky-gherkin/check"
	"github.com/spooky-labs/spooky-gherkin/parse"
)

func parsed(t *testing.T, source string) parse.Result {
	t.Helper()
	r, err := parse.Parse(source, parse.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// A Scenario Outline with many Examples tables and many placeholders, none
// matching, would be Examples x placeholders problems: the check stops at
// MaxProblems, quickly.
func TestPlaceholderCheckIsBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString("Feature: f\n  Scenario Outline: o\n    Given ")
	for i := range 20000 {
		fmt.Fprintf(&b, "<p%d>", i)
	}
	b.WriteString("\n")
	for range 20000 {
		b.WriteString("    Examples:\n      | x |\n      | 1 |\n")
	}
	source := b.String()
	if len(source) > parse.MaxSourceBytes {
		t.Fatalf("test document is %d bytes, over the limit", len(source))
	}
	r := parsed(t, source)
	start := time.Now()
	problems := check.Document(source, parse.Gherkin, r)
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("check took %v", d)
	}
	if len(problems) != check.MaxProblems+1 || problems[len(problems)-1].Rule != "too-many-problems" {
		t.Errorf("%d problems, last %+v", len(problems), problems[len(problems)-1])
	}
}

// A placeholder used twice is reported once per Examples table, at its first
// use.
func TestPlaceholderReportedOncePerExamples(t *testing.T) {
	source := "Feature: f\n  Scenario Outline: o\n    Given <a>\n    When I use <a>\n    Then <b>\n    Examples:\n      | b |\n      | 1 |\n"
	var got []string
	for _, p := range check.Document(source, parse.Gherkin, parsed(t, source)) {
		got = append(got, fmt.Sprintf("%s@%d", p.Rule, p.Line))
	}
	if fmt.Sprint(got) != "[placeholder-without-column@3]" {
		t.Errorf("got %v", got)
	}
}

func TestPolicyIsBounded(t *testing.T) {
	var b strings.Builder
	b.WriteString("Feature: f\n")
	for i := range 3000 {
		fmt.Fprintf(&b, "  @x:%d\n  Scenario: s%d\n    Given a\n", i, i)
	}
	doc := parsed(t, b.String()).GherkinDocument
	docs := []*messages.GherkinDocument{doc, doc}
	// Every Feature-level check passes; make every tag fail instead.
	doc.Feature.Tags = nil
	for _, c := range doc.Feature.Children {
		doc.Feature.Tags = append(doc.Feature.Tags, c.Scenario.Tags...)
	}
	found := check.CheckPolicy(docs, check.Policy{AllowedTagValues: map[string][]string{"@x:": {"none"}}}, nil)
	if len(found) != check.MaxProblems+1 || found[len(found)-1].Problem.Rule != "too-many-problems" || found[len(found)-1].Document != 0 {
		t.Errorf("%d problems, last %+v", len(found), found[len(found)-1])
	}
}
