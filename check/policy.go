package check

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	messages "github.com/cucumber/messages/go/v35"
)

// Policy is a caller's own rules for Features, beyond the reference: what
// its project requires of each Feature's own tags and scenarios.
type Policy struct {
	// RequiredTagPrefixes: every Feature has a tag starting with each
	// prefix, such as "@story:".
	RequiredTagPrefixes []string `json:"required_tag_prefixes,omitempty" jsonschema:"every Feature has a tag starting with each of these, e.g. [\"@story:\"]"`
	// UniqueTagPrefixes: a tag starting with one of these is on at most one
	// of the Features checked together.
	UniqueTagPrefixes []string `json:"unique_tag_prefixes,omitempty" jsonschema:"a tag starting with one of these is on at most one Feature, e.g. [\"@story:\"]"`
	// AllowedTagValues: for a tag starting with a key, the rest of the tag
	// is one of the key's values.
	AllowedTagValues map[string][]string `json:"allowed_tag_values,omitempty" jsonschema:"for a tag starting with a key, the rest of the tag is one of its values, e.g. {\"@repo:\": [\"web\", \"api\"]}"`
	// RequireScenarios: every Feature has a Scenario, directly or in a Rule.
	RequireScenarios bool `json:"require_scenarios,omitempty" jsonschema:"every Feature has at least one Scenario"`
}

// PolicyProblem is a policy problem in one of the documents checked.
type PolicyProblem struct {
	Document int
	Problem  Problem
}

// CheckPolicy checks the Features of documents checked together against a
// policy. A nil document (one that did not parse) is skipped. lineOffsets[i]
// is added to document i's lines in messages that name another line, so
// that they agree with the lines problems are reported at.
func CheckPolicy(documents []*messages.GherkinDocument, policy Policy, lineOffsets []int64) []PolicyProblem {
	var found []PolicyProblem
	seen := map[string]int64{}
	allowed := slices.Sorted(maps.Keys(policy.AllowedTagValues))
	full := false
	for i, doc := range documents {
		if doc == nil || doc.Feature == nil {
			continue
		}
		f := doc.Feature
		add := func(at *messages.Location, format string, args ...any) {
			if full = len(found) >= MaxProblems; full {
				return
			}
			found = append(found, PolicyProblem{Document: i, Problem: Problem{
				Rule: "policy", Severity: Error, Message: fmt.Sprintf(format, args...),
				Line: at.Line, Column: max(at.Column, 1), Source: "policy",
			}})
		}
		label := fmt.Sprintf(`"%s: %s"`, f.Keyword, f.Name)
		for _, prefix := range policy.RequiredTagPrefixes {
			if !slices.ContainsFunc(f.Tags, func(t *messages.Tag) bool { return strings.HasPrefix(t.Name, prefix) }) {
				add(f.Location, "%s has no tag starting with %s.", label, prefix)
			}
		}
		var offset int64
		if i < len(lineOffsets) {
			offset = lineOffsets[i]
		}
		for _, tag := range f.Tags {
			for _, prefix := range allowed {
				values := policy.AllowedTagValues[prefix]
				if value, ok := strings.CutPrefix(tag.Name, prefix); ok && !slices.Contains(values, value) {
					add(tag.Location, `%s: "%s" is not one of %s.`, tag.Name, value, strings.Join(values, ", "))
				}
			}
			for _, prefix := range policy.UniqueTagPrefixes {
				if !strings.HasPrefix(tag.Name, prefix) {
					continue
				}
				if first, ok := seen[tag.Name]; ok {
					add(tag.Location, "%s is already used at line %d.", tag.Name, first)
				} else {
					seen[tag.Name] = tag.Location.Line + offset
				}
			}
		}
		if policy.RequireScenarios && !hasScenario(f) {
			add(f.Location, "%s has no Scenario.", label)
		}
		if full {
			return append(found, PolicyProblem{Document: i, Problem: tooMany()})
		}
	}
	return found
}

func hasScenario(f *messages.Feature) bool {
	for _, c := range f.Children {
		if c.Scenario != nil {
			return true
		}
		if c.Rule != nil && slices.ContainsFunc(c.Rule.Children, func(rc *messages.RuleChild) bool { return rc.Scenario != nil }) {
			return true
		}
	}
	return false
}
