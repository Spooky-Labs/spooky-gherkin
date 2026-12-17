// Package parse parses Gherkin with Cucumber's Go implementation
// (github.com/cucumber/gherkin/go) into Cucumber messages: the
// GherkinDocument, its pickles and its parse errors, as Cucumber's
// gherkin.Messages does for one source.
package parse

import (
	"bufio"
	"fmt"
	"reflect"
	"regexp"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"

	gherkin "github.com/cucumber/gherkin/go/v43"
	messages "github.com/cucumber/messages/go/v35"

	"github.com/spooky-labs/spooky-gherkin/markdown"
)

// GherkinModule is the Cucumber Gherkin module this package is built on.
const GherkinModule = "github.com/cucumber/gherkin/go/v43"

// GherkinVersion is the version of GherkinModule in this build, such as
// "v43.1.1": the Gherkin release whose grammar this package parses.
var GherkinVersion = moduleVersion(GherkinModule)

func moduleVersion(path string) string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range info.Deps {
			if dep.Path == path {
				if dep.Replace != nil {
					return dep.Replace.Version
				}
				return dep.Version
			}
		}
	}
	return "unknown"
}

// Syntax is how a document is written.
type Syntax string

const (
	// Gherkin is classic Gherkin, as in .feature files.
	Gherkin Syntax = "gherkin"
	// Markdown is Markdown with Gherkin, as in .feature.md files.
	Markdown Syntax = "markdown"
)

// MediaType is the media type Cucumber's Source message gives the syntax.
func (s Syntax) MediaType() messages.SourceMediaType {
	if s == Markdown {
		return messages.SourceMediaType_TEXT_X_CUCUMBER_GHERKIN_MARKDOWN
	}
	return messages.SourceMediaType_TEXT_X_CUCUMBER_GHERKIN_PLAIN
}

// DefaultURI is the uri a document gets when the caller names none.
func (s Syntax) DefaultURI() string {
	if s == Markdown {
		return "document.feature.md"
	}
	return "document.feature"
}

// MaxSourceBytes is the largest document Parse accepts.
const MaxSourceBytes = 1 << 20

// Options say how to parse a document.
type Options struct {
	// Syntax defaults to Gherkin.
	Syntax Syntax
	// URI is copied into the GherkinDocument and pickles; it defaults to
	// Syntax.DefaultURI().
	URI string
	// Language is the language of a document without a "# language:"
	// header, and of every Markdown with Gherkin document. It defaults to
	// "en".
	Language string
	// NewID makes the messages' ids; it defaults to incrementing ids from 0,
	// so the same document always gives the same messages.
	NewID func() string
}

// Result is what Cucumber makes of one document. A document with parse
// errors has no GherkinDocument and no pickles.
type Result struct {
	GherkinDocument *messages.GherkinDocument
	Pickles         []*messages.Pickle
	ParseErrors     []*messages.ParseError
}

// Parse parses one document. The error reports a bad option or a document
// over MaxSourceBytes; problems in the document itself are ParseErrors.
func Parse(source string, o Options) (result Result, err error) {
	if len(source) > MaxSourceBytes {
		return Result{}, fmt.Errorf("the document is %d bytes; the limit is %d", len(source), MaxSourceBytes)
	}
	if o.Syntax == "" {
		o.Syntax = Gherkin
	}
	if o.URI == "" {
		o.URI = o.Syntax.DefaultURI()
	}
	if o.Language == "" {
		o.Language = gherkin.DefaultDialect
	}
	if o.NewID == nil {
		o.NewID = (&messages.Incrementing{}).NewId
	}
	dialects := gherkin.DialectsBuiltin()
	if dialects.GetDialect(o.Language) == nil {
		return Result{}, fmt.Errorf("unknown language %q", o.Language)
	}
	var matcher gherkin.Matcher
	switch o.Syntax {
	case Gherkin:
		matcher = gherkin.NewLanguageMatcher(dialects, o.Language)
	case Markdown:
		if matcher, err = markdown.NewMatcher(dialects, o.Language); err != nil {
			return Result{}, err
		}
	default:
		return Result{}, fmt.Errorf("unknown syntax %q", o.Syntax)
	}
	defer func() {
		if r := recover(); r != nil {
			result, err = Result{}, fmt.Errorf("the Gherkin parser failed on this document: %v", r)
		}
	}()

	// As gherkin.ParseGherkinDocumentForLanguage, with the syntax's matcher.
	builder := gherkin.NewAstBuilder(o.NewID)
	parser := gherkin.NewParser(builder)
	parser.StopAtFirstError(false)
	if perr := parser.Parse(newScanner(source), matcher); perr != nil {
		errs, err := parseErrors(perr, o.URI)
		return Result{ParseErrors: errs}, err
	}
	// As gherkin.Messages does for a source that parses.
	doc := builder.GetGherkinDocument()
	doc.Uri = o.URI
	return Result{
		GherkinDocument: doc,
		Pickles:         gherkin.Pickles(*doc, o.URI, o.NewID),
		ParseErrors:     []*messages.ParseError{},
	}, nil
}

// location is the "(line:column): " every gherkin parse error starts with
// (parser.go, parseError.Error).
var location = regexp.MustCompile(`^\((\d+):(\d+)\): `)

// parseErrors turns the parser's error into ParseError messages, as
// gherkin.Messages does. The parser returns its errors as a slice of an
// unexported type, whose elements each print as "(line:column): message".
func parseErrors(err error, uri string) ([]*messages.ParseError, error) {
	var each []error
	if v := reflect.ValueOf(err); v.Kind() == reflect.Slice {
		for i := range v.Len() {
			e, ok := v.Index(i).Interface().(error)
			if !ok {
				return nil, fmt.Errorf("unexpected parser error %v", err)
			}
			each = append(each, e)
		}
	} else {
		each = []error{err}
	}
	out := make([]*messages.ParseError, 0, len(each))
	for _, e := range each {
		m := location.FindStringSubmatch(e.Error())
		if m == nil {
			return nil, fmt.Errorf("unexpected parser error %v", e)
		}
		line, _ := strconv.ParseInt(m[1], 10, 64)
		column, _ := strconv.ParseInt(m[2], 10, 64)
		out = append(out, &messages.ParseError{
			Message: e.Error(),
			Source: &messages.SourceReference{
				Uri:      uri,
				Location: &messages.Location{Line: line, Column: column},
			},
		})
	}
	return out, nil
}

// scanner is gherkin's scanner (gherkin.go, NewScanner and Scan) with a
// buffer that holds a whole document: gherkin's bufio.Scanner stops at a
// 64 KiB line, and its parser then dereferences a nil line.
type scanner struct {
	s    *bufio.Scanner
	line int
}

func newScanner(source string) *scanner {
	s := bufio.NewScanner(strings.NewReader(source))
	s.Buffer(make([]byte, 0, 64*1024), MaxSourceBytes+1)
	return &scanner{s: s}
}

func (t *scanner) Scan() (line *gherkin.Line, atEOF bool, err error) {
	if !t.s.Scan() {
		if err = t.s.Err(); err != nil {
			return nil, false, err
		}
		atEOF = true
	}
	t.line++
	text := t.s.Text()
	return &gherkin.Line{
		LineText:        text,
		LineNumber:      t.line,
		TrimmedLineText: strings.TrimLeft(text, " \t"),
		AtEof:           atEOF,
	}, atEOF, nil
}

// Language is one of the spoken languages Gherkin supports.
type Language = gherkin.Dialect

// Languages lists the languages of Cucumber's gherkin-languages.json, by
// code.
func Languages() []*Language {
	// DialectsBuiltin returns an unexported map type.
	v := reflect.ValueOf(gherkin.DialectsBuiltin())
	if v.Kind() != reflect.Map {
		panic("gherkin.DialectsBuiltin is no longer a map")
	}
	out := make([]*Language, 0, v.Len())
	for _, key := range v.MapKeys() {
		d, ok := v.MapIndex(key).Interface().(*gherkin.Dialect)
		if !ok {
			panic("gherkin.DialectsBuiltin no longer holds *gherkin.Dialect")
		}
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b *Language) int { return strings.Compare(a.Language, b.Language) })
	return out
}

// LanguageCodes lists the codes of Languages.
func LanguageCodes() []string {
	var codes []string
	for _, l := range Languages() {
		codes = append(codes, l.Language)
	}
	return codes
}
