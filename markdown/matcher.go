// Package markdown reads Gherkin out of Markdown, in the two ways this module
// supports:
//
//   - Markdown with Gherkin (MDG), Cucumber's Markdown dialect for .feature.md
//     files (https://github.com/cucumber/gherkin/blob/main/MARKDOWN_WITH_GHERKIN.md):
//     NewMatcher lets Cucumber's own Go parser read it.
//   - Fenced code blocks tagged gherkin in an ordinary Markdown document, each
//     one a whole Gherkin document: CodeBlocks finds them.
//
// NewMatcher is a port of the JavaScript GherkinInMarkdownTokenMatcher of
// @cucumber/gherkin (https://github.com/cucumber/gherkin), MIT, Copyright (c)
// 2017 Cucumber Ltd, Gaspar Nagy, Björn Rasmusson, Peter Sergeant, and
// contributors.
package markdown

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	gherkin "github.com/cucumber/gherkin/go/v43"
	messages "github.com/cucumber/messages/go/v35"
)

// Cucumber implements MDG in JavaScript (GherkinInMarkdownTokenMatcher.ts),
// and its Go module has no Markdown matcher. This file ports that matcher
// to the Go parser's Matcher interface at gherkin v43.1.1, rule for rule,
// including the order and side effects of MatchEmpty, which tries every other
// match first. Where the AST cannot tell them apart, token columns follow
// Cucumber's Python port, which produced the testdata/*.feature.md.tokens
// files the tests compare against.

// KeywordPrefix values from the JavaScript matcher.
const (
	bulletPrefix = `^(\s*[*+-]\s*)` // https://spec.commonmark.org/0.29/#bullet-list-marker
	headerPrefix = `^(#{1,6}\s)`
)

var (
	// DEFAULT_DOC_STRING_SEPARATOR: three or more backticks, then the media type.
	openDocString = regexp.MustCompile("^(```+)(.*)")
	tag           = regexp.MustCompile("`(@[^`]+)`")
	// Data tables and Examples tables are indented 2-5 spaces, so a table in
	// the prose is not read as one.
	tableRow      = regexp.MustCompile(`^\s\s\s?\s?\s?\|`)
	separatorCell = regexp.MustCompile(`^:?-+:?$`)
)

type matcher struct {
	language string
	dialect  *gherkin.Dialect
	// classic parses table cells exactly as Cucumber's classic matcher does.
	classic gherkin.Matcher

	feature, background, rule, scenario, scenarioOutline, examples, step *regexp.Regexp
	keywordTypes                                                         map[string][]messages.StepKeywordType

	// closeDocString is the fence that closes the open doc string; "" when
	// none is open.
	closeDocString     string
	indentToRemove     int
	matchedFeatureLine bool
}

// NewMatcher returns a matcher for Cucumber's Go parser that reads Markdown
// with Gherkin in the given language. MDG has no "# language:" header: the
// whole document is in one language.
func NewMatcher(dialects gherkin.DialectProvider, language string) (gherkin.Matcher, error) {
	d := dialects.GetDialect(language)
	if d == nil {
		return nil, fmt.Errorf("language not supported: %s", language)
	}
	m := &matcher{
		language:     language,
		dialect:      d,
		classic:      gherkin.NewLanguageMatcher(dialects, language),
		keywordTypes: map[string][]messages.StepKeywordType{},
	}
	k := d.Keywords
	for _, kt := range []struct {
		keywords []string
		kind     messages.StepKeywordType
	}{
		{k["given"], messages.StepKeywordType_CONTEXT},
		{k["when"], messages.StepKeywordType_ACTION},
		{k["then"], messages.StepKeywordType_OUTCOME},
		{slices.Concat(k["and"], k["but"]), messages.StepKeywordType_CONJUNCTION},
	} {
		for _, keyword := range kt.keywords {
			m.keywordTypes[keyword] = append(m.keywordTypes[keyword], kt.kind)
		}
	}
	// Step keywords, without "* " (a list item marker in Markdown), longest
	// first so that a keyword is not read as a shorter one it starts with.
	var steps []string
	for _, keyword := range slices.Concat(k["given"], k["when"], k["then"], k["and"], k["but"]) {
		if keyword != "* " && !slices.Contains(steps, keyword) {
			steps = append(steps, keyword)
		}
	}
	slices.SortStableFunc(steps, func(a, b string) int {
		return utf8.RuneCountInString(b) - utf8.RuneCountInString(a)
	})
	m.feature = titleLine(headerPrefix, k["feature"], ":")
	m.background = titleLine(headerPrefix, k["background"], ":")
	m.rule = titleLine(headerPrefix, k["rule"], ":")
	m.scenario = titleLine(headerPrefix, k["scenario"], ":")
	m.scenarioOutline = titleLine(headerPrefix, k["scenarioOutline"], ":")
	m.examples = titleLine(headerPrefix, k["examples"], ":")
	m.step = titleLine(bulletPrefix, steps, "")
	m.Reset()
	return m, nil
}

func titleLine(prefix string, keywords []string, suffix string) *regexp.Regexp {
	quoted := make([]string, len(keywords))
	for i, keyword := range keywords {
		quoted[i] = regexp.QuoteMeta(keyword)
	}
	return regexp.MustCompile(prefix + "(" + strings.Join(quoted, "|") + ")" + regexp.QuoteMeta(suffix) + "(.*)")
}

func (m *matcher) Reset() {
	m.closeDocString = ""
	m.indentToRemove = 0
	m.matchedFeatureLine = false
}

func (m *matcher) token(line *gherkin.Line, kind gherkin.TokenType, indent int) *gherkin.Token {
	return &gherkin.Token{
		Type:           kind,
		GherkinDialect: m.language,
		Location:       &gherkin.Location{Line: line.LineNumber, Column: indent + 1},
	}
}

func (m *matcher) MatchEOF(line *gherkin.Line) (bool, *gherkin.Token, error) {
	if !line.IsEof() {
		return false, nil, nil
	}
	return true, m.token(line, gherkin.TokenTypeEOF, line.Indent()), nil
}

// MatchEmpty reads every line that is not Gherkin as empty: in MDG, prose is
// not a description. It tries every other match first, in the JavaScript
// matcher's order, and keeps their side effects on the matcher's state.
func (m *matcher) MatchEmpty(line *gherkin.Line) (bool, *gherkin.Token, error) {
	result := line.IsEmpty()
	matched := false
	for _, match := range []func(*gherkin.Line) (bool, *gherkin.Token, error){
		m.MatchTagLine, m.MatchFeatureLine, m.MatchScenarioLine, m.MatchBackgroundLine,
		m.MatchExamplesLine, m.MatchRuleLine, m.MatchTableRow, m.MatchComment,
		m.MatchLanguage, m.MatchDocStringSeparator, m.MatchEOF, m.MatchStepLine,
	} {
		if ok, _, _ := match(line); ok {
			matched = true
			break
		}
	}
	if !matched {
		result = true
	}
	if !result {
		return false, nil, nil
	}
	return true, m.token(line, gherkin.TokenTypeEmpty, 0), nil
}

// MatchComment reads the delimiter row of a GFM table as a line to skip, so
// the table's other rows form one data table. MDG has no comments.
func (m *matcher) MatchComment(line *gherkin.Line) (bool, *gherkin.Token, error) {
	if !line.StartsWith("|") || !m.isTableSeparator(line) {
		return false, nil, nil
	}
	return true, m.token(line, gherkin.TokenTypeEmpty, 0), nil
}

func (m *matcher) MatchTagLine(line *gherkin.Line) (bool, *gherkin.Token, error) {
	found := tag.FindAllStringSubmatchIndex(line.TrimmedLineText, -1)
	if len(found) == 0 {
		return false, nil, nil
	}
	t := m.token(line, gherkin.TokenTypeTagLine, line.Indent())
	for _, f := range found {
		t.Items = append(t.Items, &gherkin.LineSpan{
			Column: line.Indent() + utf8.RuneCountInString(line.TrimmedLineText[:f[0]]) + 2,
			Text:   line.TrimmedLineText[f[2]:f[3]],
		})
	}
	return true, t, nil
}

// MatchFeatureLine matches "# Feature: name" or, as the document's first
// Gherkin line, any line: its text becomes the Feature's name, so an MDG
// document need not start with a Feature heading.
func (m *matcher) MatchFeatureLine(line *gherkin.Line) (bool, *gherkin.Token, error) {
	if m.matchedFeatureLine {
		return false, nil, nil
	}
	ok, t, err := m.matchTitleLine(line, m.feature, gherkin.TokenTypeFeatureLine)
	if !ok {
		t = m.token(line, gherkin.TokenTypeFeatureLine, line.Indent())
		t.Text = line.TrimmedLineText
	}
	m.matchedFeatureLine = true
	return true, t, err
}

func (m *matcher) MatchRuleLine(line *gherkin.Line) (bool, *gherkin.Token, error) {
	return m.matchTitleLine(line, m.rule, gherkin.TokenTypeRuleLine)
}

func (m *matcher) MatchBackgroundLine(line *gherkin.Line) (bool, *gherkin.Token, error) {
	return m.matchTitleLine(line, m.background, gherkin.TokenTypeBackgroundLine)
}

func (m *matcher) MatchScenarioLine(line *gherkin.Line) (bool, *gherkin.Token, error) {
	if ok, t, err := m.matchTitleLine(line, m.scenario, gherkin.TokenTypeScenarioLine); ok {
		return ok, t, err
	}
	return m.matchTitleLine(line, m.scenarioOutline, gherkin.TokenTypeScenarioLine)
}

func (m *matcher) MatchExamplesLine(line *gherkin.Line) (bool, *gherkin.Token, error) {
	return m.matchTitleLine(line, m.examples, gherkin.TokenTypeExamplesLine)
}

func (m *matcher) MatchStepLine(line *gherkin.Line) (bool, *gherkin.Token, error) {
	return m.matchTitleLine(line, m.step, gherkin.TokenTypeStepLine)
}

func (m *matcher) matchTitleLine(line *gherkin.Line, re *regexp.Regexp, kind gherkin.TokenType) (bool, *gherkin.Token, error) {
	match := re.FindStringSubmatch(line.TrimmedLineText)
	if match == nil {
		return false, nil, nil
	}
	t := m.token(line, kind, line.Indent()+utf8.RuneCountInString(match[1]))
	t.Keyword = match[2]
	// Only step keywords have a type; one in more than one list is Unknown.
	if types, ok := m.keywordTypes[match[2]]; ok {
		t.KeywordType = types[0]
		if len(types) > 1 {
			t.KeywordType = messages.StepKeywordType_UNKNOWN
		}
	}
	t.Text = strings.TrimSpace(match[3])
	return true, t, nil
}

// MatchDocStringSeparator opens a doc string at a fence of three or more
// backticks, the rest of the line being its media type, and closes it at a
// line that is exactly the same fence.
func (m *matcher) MatchDocStringSeparator(line *gherkin.Line) (bool, *gherkin.Token, error) {
	var fence, mediaType string
	if m.closeDocString == "" {
		match := openDocString.FindStringSubmatch(line.TrimmedLineText)
		if match == nil {
			return false, nil, nil
		}
		fence, mediaType = match[1], match[2]
		m.closeDocString = fence
		m.indentToRemove = line.Indent()
	} else {
		if line.TrimmedLineText != m.closeDocString {
			return false, nil, nil
		}
		fence = m.closeDocString
		m.closeDocString = ""
	}
	t := m.token(line, gherkin.TokenTypeDocStringSeparator, line.Indent())
	t.Keyword = fence
	t.Text = mediaType
	return true, t, nil
}

// MatchTableRow matches a table row indented 2-5 spaces, other than the GFM
// delimiter row.
func (m *matcher) MatchTableRow(line *gherkin.Line) (bool, *gherkin.Token, error) {
	if !tableRow.MatchString(line.LineText) || m.isTableSeparator(line) {
		return false, nil, nil
	}
	_, cells, err := m.classic.MatchTableRow(line)
	if err != nil {
		return false, nil, err
	}
	t := m.token(line, gherkin.TokenTypeTableRow, line.Indent())
	t.Keyword = "|"
	t.Items = cells.Items
	return true, t, nil
}

// MatchLanguage never matches: MDG has no "# language:" header, by design.
func (m *matcher) MatchLanguage(*gherkin.Line) (bool, *gherkin.Token, error) {
	return false, nil, nil
}

// MatchOther returns a doc string's line, less the indent of its opening
// fence.
func (m *matcher) MatchOther(line *gherkin.Line) (bool, *gherkin.Token, error) {
	t := m.token(line, gherkin.TokenTypeOther, 0)
	if m.indentToRemove > line.Indent() {
		t.Text = line.TrimmedLineText
	} else {
		t.Text = line.LineText[m.indentToRemove:]
	}
	return true, t, nil
}

// isTableSeparator reports whether a line is a GFM table's delimiter row:
// one of its cells is dashes, optionally between colons.
func (m *matcher) isTableSeparator(line *gherkin.Line) bool {
	ok, t, err := m.classic.MatchTableRow(line)
	if !ok || err != nil {
		return false
	}
	for _, cell := range t.Items {
		if separatorCell.MatchString(cell.Text) {
			return true
		}
	}
	return false
}
