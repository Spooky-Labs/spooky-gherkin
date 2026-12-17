package markdown

import (
	"testing"

	gherkin "github.com/cucumber/gherkin/go/v43"
	messages "github.com/cucumber/messages/go/v35"
)

type dialects map[string]*gherkin.Dialect

func (d dialects) GetDialect(language string) *gherkin.Dialect { return d[language] }

// A step keyword in more than one of the given, when, then, and and but lists
// has the Unknown type, as in GherkinInMarkdownTokenMatcher.matchTitleLine.
// No language in gherkin-languages.json has one today, so the test makes one.
func TestSharedStepKeywordIsUnknown(t *testing.T) {
	en := gherkin.DialectsBuiltin().GetDialect("en")
	shared := &gherkin.Dialect{Language: "xx", Name: "Test", Native: "Test", Keywords: map[string][]string{}}
	for k, v := range en.Keywords {
		shared.Keywords[k] = v
	}
	shared.Keywords["and"] = append([]string{"Given "}, en.Keywords["and"]...)
	for _, c := range []struct {
		d    *gherkin.Dialect
		want messages.StepKeywordType
	}{{en, messages.StepKeywordType_CONTEXT}, {shared, messages.StepKeywordType_UNKNOWN}} {
		m, err := NewMatcher(dialects{"xx": c.d}, "xx")
		if err != nil {
			t.Fatal(err)
		}
		ok, token, err := m.MatchStepLine(&gherkin.Line{LineText: "* Given a", TrimmedLineText: "* Given a", LineNumber: 1})
		if !ok || err != nil || token.KeywordType != c.want {
			t.Errorf("%s: ok %v, err %v, type %q, want %q", c.d.Name, ok, err, token.KeywordType, c.want)
		}
	}
}
