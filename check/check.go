// Package check checks parsed Gherkin against Cucumber's Gherkin reference
// (https://cucumber.io/docs/gherkin/reference/) and against a caller's own
// policy for Feature tags.
package check

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	gherkin "github.com/cucumber/gherkin/go/v43"
	messages "github.com/cucumber/messages/go/v35"

	"github.com/spooky-labs/spooky-gherkin/parse"
)

// Reference is Cucumber's Gherkin reference, which each rule cites.
const Reference = "https://cucumber.io/docs/gherkin/reference/"

// Severity says whether a problem breaks a rule or departs from guidance.
type Severity string

const (
	// Error: the document breaks a rule of Gherkin, or of the caller's
	// policy.
	Error Severity = "error"
	// Warning: the document departs from the reference's guidance.
	Warning Severity = "warning"
)

// Problem is one thing wrong with a document.
type Problem struct {
	Rule     string   `json:"rule" jsonschema:"identifier of the rule that found the problem"`
	Severity Severity `json:"severity" jsonschema:"error: breaks a rule; warning: departs from the reference's guidance"`
	Message  string   `json:"message"`
	Line     int64    `json:"line" jsonschema:"line from 1: in the document, or in the Markdown for markdown_code_blocks"`
	Column   int64    `json:"column" jsonschema:"column from 1"`
	Source   string   `json:"source" jsonschema:"the section of Cucumber's Gherkin reference the rule comes from, or policy"`
	// Block is the code block's index, for a problem in a Markdown
	// document's gherkin code blocks.
	Block *int `json:"block,omitempty" jsonschema:"for markdown_code_blocks: index of the code block"`
}

// languageHeader is the classic matcher's language pattern (matcher.go).
var languageHeader = regexp.MustCompile(`^\s*#\s*language\s*:\s*([a-zA-Z\-_]+)\s*$`)

var placeholder = regexp.MustCompile(`<([^<>]+)>`)

// MaxProblems is the most problems reported for one document, and for one
// policy check. Past it, checking stops and a too-many-problems warning
// ends the list, so a large document cannot make the work quadratic.
const MaxProblems = 1000

func tooMany() Problem {
	return Problem{
		Rule: "too-many-problems", Severity: Warning, Line: 1, Column: 1, Source: "limit",
		Message: fmt.Sprintf("Checking stopped after %d problems; fix these and check again.", MaxProblems),
	}
}

// Document checks one parsed document against the reference: its parse
// errors, then, if it parsed, the reference's rules and guidance.
func Document(source string, syntax parse.Syntax, result parse.Result) []Problem {
	var problems []Problem
	for _, e := range result.ParseErrors {
		line, column := int64(1), int64(1)
		if e.Source != nil && e.Source.Location != nil {
			line, column = e.Source.Location.Line, max(e.Source.Location.Column, 1)
		}
		problems = append(problems, Problem{Rule: "parse-error", Severity: Error, Message: e.Message, Line: line, Column: column, Source: Reference})
	}
	if syntax == parse.Gherkin {
		problems = append(problems, languageHeaders(source)...)
	}
	if len(result.ParseErrors) > 0 {
		return problems
	}
	var feature *messages.Feature
	if result.GherkinDocument != nil {
		feature = result.GherkinDocument.Feature
	}
	if feature == nil {
		return append(problems, Problem{
			Rule: "no-feature", Severity: Warning, Line: 1, Column: 1, Source: Reference + "#feature",
			Message: "The document has no Feature, so it describes no behaviour and runs nothing.",
		})
	}
	c := &checker{dialect: gherkin.DialectsBuiltin().GetDialect(feature.Language), uses: map[string]map[messages.StepKeywordType]*messages.Step{}}
	for _, child := range feature.Children {
		c.child(child.Background, child.Scenario)
		if r := child.Rule; r != nil {
			if !slices.ContainsFunc(r.Children, func(rc *messages.RuleChild) bool { return rc.Scenario != nil }) {
				c.add("rule-without-scenarios", r.Location, "#rule",
					`"%s: %s" has no scenarios. The reference: "A Rule should contain one or more scenarios that illustrate the particular rule."`, r.Keyword, r.Name)
			}
			for _, rc := range r.Children {
				c.child(rc.Background, rc.Scenario)
			}
		}
	}
	c.sameText()
	problems = append(problems, c.problems...)
	if c.full() {
		problems = append(problems, tooMany())
	}
	return problems
}

type checker struct {
	dialect  *gherkin.Dialect
	problems []Problem
	// uses maps a step's text to the first step of each kind with it.
	uses  map[string]map[messages.StepKeywordType]*messages.Step
	order []string
}

func (c *checker) full() bool { return len(c.problems) >= MaxProblems }

func (c *checker) add(rule string, at *messages.Location, section, format string, args ...any) {
	if c.full() {
		return
	}
	c.problems = append(c.problems, Problem{
		Rule: rule, Severity: Warning, Message: fmt.Sprintf(format, args...),
		Line: at.Line, Column: max(at.Column, 1), Source: Reference + section,
	})
}

func (c *checker) child(b *messages.Background, s *messages.Scenario) {
	if b != nil {
		c.background(b)
	}
	if s != nil {
		c.scenario(s)
	}
}

func (c *checker) background(b *messages.Background) {
	if len(b.Steps) == 0 {
		c.add("background-without-steps", b.Location, "#background",
			`"%s" has no steps. The reference: a Background "can contain one or more Given steps".`, b.Keyword)
	}
	if len(b.Steps) > 4 {
		c.add("background-too-long", b.Location, "#tips-for-using-background",
			`"%s" has %d steps. The reference: "If the Background is more than 4 lines long, consider moving some of the irrelevant details into higher-level steps."`, b.Keyword, len(b.Steps))
	}
	for i, kind := range resolve(b.Steps) {
		if kind == messages.StepKeywordType_ACTION || kind == messages.StepKeywordType_OUTCOME {
			word := "When"
			if kind == messages.StepKeywordType_OUTCOME {
				word = "Then"
			}
			s := b.Steps[i]
			c.add("background-step-not-given", s.Location, "#background",
				`"%s %s" is a %s step in a Background, which runs before each scenario. The reference: a Background "can contain one or more Given steps".`, strings.TrimSpace(s.Keyword), s.Text, word)
		}
	}
	c.steps(b.Steps)
}

func (c *checker) scenario(s *messages.Scenario) {
	if slices.Contains(c.dialect.ScenarioOutlineKeywords(), s.Keyword) && len(s.Examples) == 0 {
		c.add("scenario-outline-without-examples", s.Location, "#scenario-outline",
			`"%s: %s" has no Examples. The reference: "A Scenario Outline must contain one or more Examples (or Scenarios) section(s)." Without one, Cucumber runs its steps once, with the <placeholders> left as text.`, s.Keyword, s.Name)
		c.problems[len(c.problems)-1].Severity = Error
	}
	// Each placeholder name once, at its first use: the Examples loop below
	// is then bounded by the header cells it reads and by MaxProblems.
	var names []site
	at := map[string]bool{}
	for _, site := range placeholderSites(s) {
		for _, m := range placeholder.FindAllStringSubmatch(site.text, -1) {
			if !at[m[1]] {
				at[m[1]] = true
				names = append(names, site)
				names[len(names)-1].text = m[1]
			}
		}
	}
	for _, e := range s.Examples {
		if c.full() {
			return
		}
		if len(e.TableBody) == 0 {
			c.add("examples-without-rows", e.Location, "#scenario-outline",
				`"%s" under "%s" has no rows below its header, so the scenario runs zero times. The reference: it runs "once for each row in the Examples section beneath it (not counting the first header row)".`, e.Keyword, s.Name)
		}
		headers := map[string]bool{}
		if e.TableHeader != nil {
			for _, cell := range e.TableHeader.Cells {
				headers[cell.Value] = true
			}
		}
		for _, name := range names {
			if c.full() {
				return
			}
			if !headers[name.text] {
				c.add("placeholder-without-column", name.at, "#scenario-outline",
					`<%s> matches no column of "%s" at line %d, so it stays as literal text. The reference: parameters "reference headers in the examples table".`, name.text, e.Keyword, e.Location.Line)
			}
		}
	}
	if n := len(s.Steps); n < 3 || n > 5 {
		plural := "s"
		if n == 1 {
			plural = ""
		}
		c.add("example-step-count", s.Location, "#example",
			`"%s: %s" has %d step%s. The reference: "we recommend 3-5 steps per example".`, s.Keyword, s.Name, n, plural)
	}
	c.steps(s.Steps)
}

func (c *checker) steps(steps []*messages.Step) {
	if len(steps) > 0 && steps[0].KeywordType == messages.StepKeywordType_CONJUNCTION {
		s := steps[0]
		c.add("first-step-conjunction", s.Location, "#and-but",
			`"%s %s" is a first step, but And and But continue the step before them. The reference: use them "for number 2 and upwards".`, strings.TrimSpace(s.Keyword), s.Text)
	}
	for i, kind := range resolve(steps) {
		if kind == messages.StepKeywordType_UNKNOWN || kind == messages.StepKeywordType_CONJUNCTION || kind == "" {
			continue
		}
		text := steps[i].Text
		if c.uses[text] == nil {
			c.uses[text] = map[messages.StepKeywordType]*messages.Step{}
			c.order = append(c.order, text)
		}
		if c.uses[text][kind] == nil {
			c.uses[text][kind] = steps[i]
		}
	}
}

// sameText reports step text used with more than one kind of keyword: the
// steps after the first all run the same step definition.
func (c *checker) sameText() {
	for _, text := range c.order {
		uses := c.uses[text]
		if len(uses) < 2 {
			continue
		}
		steps := slices.SortedFunc(maps.Values(uses), func(a, b *messages.Step) int {
			return int(a.Location.Line - b.Location.Line)
		})
		var kinds []string
		for _, s := range steps {
			kinds = append(kinds, string(s.KeywordType))
		}
		for _, s := range steps[1:] {
			c.add("same-text-different-keyword", s.Location, "#steps",
				`"%s" is used as more than one kind of step (%s). The reference: "Keywords are not taken into account when looking for a step definition", so these steps all run the same step definition.`, text, strings.Join(kinds, ", "))
		}
	}
}

// resolve gives each step its kind after And and But take the kind of the
// step before them, as Cucumber's pickle compiler does.
func resolve(steps []*messages.Step) []messages.StepKeywordType {
	out := make([]messages.StepKeywordType, len(steps))
	previous := messages.StepKeywordType_UNKNOWN
	for i, s := range steps {
		kind := s.KeywordType
		if kind == messages.StepKeywordType_CONJUNCTION {
			kind = previous
		} else {
			previous = kind
		}
		out[i] = kind
	}
	return out
}

type site struct {
	text string
	at   *messages.Location
}

// placeholderSites is the text of a scenario that Cucumber fills in from
// Examples: its name, its steps' text and their arguments.
func placeholderSites(s *messages.Scenario) []site {
	sites := []site{{s.Name, s.Location}}
	for _, step := range s.Steps {
		sites = append(sites, site{step.Text, step.Location})
		if d := step.DocString; d != nil {
			sites = append(sites, site{d.Content, d.Location})
			if d.MediaType != "" {
				sites = append(sites, site{d.MediaType, d.Location})
			}
		}
		if t := step.DataTable; t != nil {
			for _, row := range t.Rows {
				for _, cell := range row.Cells {
					sites = append(sites, site{cell.Value, cell.Location})
				}
			}
		}
	}
	return sites
}

// languageHeaders reports "# language:" lines below the first line, which
// Gherkin reads as comments.
func languageHeaders(source string) []Problem {
	var problems []Problem
	for i, line := range strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n") {
		if i == 0 || !languageHeader.MatchString(line) {
			continue
		}
		problems = append(problems, Problem{
			Rule: "language-header-position", Severity: Warning, Source: Reference + "#spoken-languages",
			Line: int64(i + 1), Column: int64(strings.Index(line, "#") + 1),
			Message: fmt.Sprintf(`"%s" is on line %d. The reference: "A # language: header on the first line of a feature file tells Cucumber what spoken language to use".`, strings.TrimSpace(line), i+1),
		})
	}
	return problems
}
