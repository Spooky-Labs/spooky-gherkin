// Package server serves spooky-gherkin's MCP tools: Gherkin parsing,
// compiling, validation, Markdown extraction and languages, on Cucumber's Go
// implementation of Gherkin.
package server

import (
	"context"
	"fmt"
	"math"
	"reflect"
	"runtime/debug"
	"slices"
	"time"

	"github.com/cucumber/messages/go/v35"
	tagexpressions "github.com/cucumber/tag-expressions/go/v11"
	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"golang.org/x/time/rate"

	"github.com/spooky-labs/spooky-gherkin/check"
	"github.com/spooky-labs/spooky-gherkin/markdown"
	"github.com/spooky-labs/spooky-gherkin/parse"
)

// Name is the server's name in its MCP implementation info.
const Name = "spooky-gherkin"

// version is set at link time, as the image build does:
// -ldflags "-X github.com/spooky-labs/spooky-gherkin/server.version=main-abc1234".
// The linker can set only a string variable without an initializer.
var version string

// Version is this build's version: the one set at link time, else the module
// version when built with go install, else "dev".
var Version = buildVersion()

func buildVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// Options configure a server.
type Options struct {
	// CallsPerMinute bounds tool calls across the server; 0 means no bound.
	CallsPerMinute int
}

func instructions() string {
	return fmt.Sprintf(`Tools for Gherkin, the language of Cucumber's executable specifications, built on Cucumber's own Go parser and pickle compiler: Gherkin %s (%s), including Rule, and Markdown with Gherkin.
Every tool is read-only and works only on the text you pass it.
- gherkin_validate: check a document against Cucumber's Gherkin reference before sharing it.
- gherkin_parse, gherkin_compile: the syntax tree, and the scenarios Cucumber would run.
- gherkin_extract_markdown: the `+"```gherkin"+` code blocks of a Markdown document, each parsed.
- gherkin_languages: the spoken languages Gherkin supports and their keywords.`, parse.GherkinVersion, parse.GherkinModule)
}

var readOnly = &mcp.ToolAnnotations{ReadOnlyHint: true, DestructiveHint: ptr(false), IdempotentHint: true, OpenWorldHint: ptr(false)}

func ptr[T any](v T) *T { return &v }

// New returns a server with every tool registered.
func New(o Options) *mcp.Server {
	s := mcp.NewServer(&mcp.Implementation{
		Name:        Name,
		Title:       "Spooky Gherkin",
		Version:     Version,
		Description: fmt.Sprintf("Gherkin tools on Cucumber's Go parser, Gherkin %s.", parse.GherkinVersion),
		WebsiteURL:  "https://github.com/Spooky-Labs/spooky-gherkin",
	}, &mcp.ServerOptions{
		Instructions: instructions(),
		// Only tools, and the list never changes. Inferred, the capabilities
		// would add logging (deprecated in MCP 2026-07-28) and listChanged.
		Capabilities: &mcp.ServerCapabilities{Tools: &mcp.ToolCapabilities{ListChanged: false}},
	})
	s.AddReceivingMiddleware(onlyTools)
	if o.CallsPerMinute > 0 {
		s.AddReceivingMiddleware(rateLimit(o.CallsPerMinute))
	}
	add(s, "gherkin_parse", "Parse Gherkin", `Parse one Gherkin document with Cucumber's parser. Returns gherkinDocument, the syntax tree in Cucumber's message format, and parseErrors, each with its line and column.
A document with parse errors is still a successful call, without a gherkinDocument: read parseErrors.
Use gherkin_validate to also check Cucumber's reference rules, gherkin_compile for the scenarios Cucumber would run, and gherkin_extract_markdown for `+"```gherkin"+` code blocks inside Markdown.`, parseTool)
	add(s, "gherkin_compile", "Compile Gherkin to pickles", `Compile one Gherkin document into pickles, the scenarios Cucumber runs. There is one pickle per Scenario and one per Examples row of a Scenario Outline, with <placeholders> filled in from the row. Background steps come first, and each pickle carries the tags of its Feature, Rule, Scenario and Examples.
tag_expression keeps only the pickles whose tags match a Cucumber tag expression, such as "@smoke and not @slow".
A document with parse errors compiles to no pickles: read parseErrors.`, compileTool)
	add(s, "gherkin_validate", "Validate Gherkin", `Check Gherkin against Cucumber's Gherkin reference (https://cucumber.io/docs/gherkin/reference/). Errors are parse errors and rules the reference states as requirements; warnings are its guidance, such as 3-5 steps per example. Each problem names the reference section it comes from. valid is true when there are no errors.
syntax 'markdown_code_blocks' checks every `+"```gherkin"+` code block of a Markdown document as its own Gherkin document, and reports lines of the Markdown.
policy adds the caller's own rules on each Feature's tags and scenarios, such as a required, unique @story: tag; they are reported as errors with source "policy".`, validateTool)
	add(s, "gherkin_extract_markdown", "Extract Gherkin from Markdown", `Find every fenced code block tagged gherkin (`+"```gherkin"+`) in a Markdown document and parse each one as its own Gherkin document, for example a product spec whose stories are each one Feature.
Each block reports the Markdown line of its opening fence, its source, its gherkinDocument and its parseErrors. Lines inside a block's results count from the block's first line: add lineOffset for the Markdown line.
For a whole .feature.md file written in Markdown with Gherkin, use gherkin_parse with syntax 'markdown' instead.`, extractTool)
	add(s, "gherkin_languages", "Gherkin languages", `List the spoken languages Gherkin supports, from Cucumber's gherkin-languages.json: each code with its English and native name.
Pass language for that language's keywords. A classic Gherkin document chooses its language with a "# language: <code>" header on its first line; a Markdown with Gherkin document has no header, and is parsed in default_language.`, languagesTool)
	return s
}

// add registers a tool with schemas inferred from its input and output types,
// with the enums and bounds of schemaTypes.
func add[In, Out any](s *mcp.Server, name, title, description string, h mcp.ToolHandlerFor[In, Out]) {
	in := must(jsonschema.For[In](forOptions))
	limitStrings(in)
	out := must(schemaFor[Out]())
	mcp.AddTool(s, &mcp.Tool{
		Name: name, Title: title, Description: description,
		InputSchema: in, OutputSchema: out, Annotations: readOnly,
	}, h)
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// limitStrings bounds every free-text input: the documents by
// parse.MaxSourceBytes (which bounds their characters too), the rest at 1000
// characters.
func limitStrings(s *jsonschema.Schema) {
	for name, p := range s.Properties {
		switch {
		case name == "source" || name == "markdown":
			p.MaxLength = ptr(parse.MaxSourceBytes)
		case p.Type == "string" && p.Enum == nil && p.MaxLength == nil:
			p.MinLength, p.MaxLength = ptr(1), ptr(1000)
		}
		limitStrings(p)
		if p.Items != nil {
			limitStrings(p.Items)
			if p.Items.Type == "string" && p.Items.MaxLength == nil {
				p.Items.MinLength, p.Items.MaxLength = ptr(1), ptr(200)
			}
			p.MaxItems = ptr(100)
		}
		if p.AdditionalProperties != nil && p.AdditionalProperties.Items != nil {
			p.MaxProperties = ptr(100)
			p.AdditionalProperties.Items.MaxLength = ptr(200)
			p.AdditionalProperties.MaxItems = ptr(1000)
		}
	}
}

// languageCode is a language a document is parsed in, "en" by default.
type languageCode string

// languageFilter is an optional language code, with no default: the SDK
// fills in schema defaults before a handler runs.
type languageFilter string

type validateSyntax string

var forOptions = &jsonschema.ForOptions{TypeSchemas: map[reflect.Type]*jsonschema.Schema{
	reflect.TypeFor[parse.Syntax](): {
		Type: "string", Enum: []any{"gherkin", "markdown"}, Default: []byte(`"gherkin"`),
		Description: "'gherkin' for classic Gherkin (.feature files); 'markdown' for Markdown with Gherkin (.feature.md files), where Feature, Rule, Background, Scenario and Examples are Markdown headings and steps are list items.",
	},
	reflect.TypeFor[validateSyntax](): {
		Type: "string", Enum: []any{"gherkin", "markdown", "markdown_code_blocks"}, Default: []byte(`"gherkin"`),
		Description: "'gherkin' (.feature), 'markdown' (Markdown with Gherkin, .feature.md), or 'markdown_code_blocks': a Markdown document whose ```gherkin code blocks each hold one Gherkin document.",
	},
	reflect.TypeFor[languageCode]():   {Type: "string", Enum: languageEnum(), Default: []byte(`"en"`)},
	reflect.TypeFor[languageFilter](): {Type: "string", Enum: languageEnum()},
}}

func languageEnum() []any {
	var codes []any
	for _, c := range parse.LanguageCodes() {
		codes = append(codes, c)
	}
	return codes
}

// document is the input every parsing tool shares.
type document struct {
	Source          string       `json:"source" jsonschema:"the Gherkin document"`
	Syntax          parse.Syntax `json:"syntax,omitempty"`
	URI             string       `json:"uri,omitempty" jsonschema:"path of the document, copied into the returned messages; defaults to document.feature (or document.feature.md)"`
	DefaultLanguage languageCode `json:"default_language,omitempty" jsonschema:"language of a document without a '# language:' header, and of every Markdown with Gherkin document; gherkin_languages lists the codes"`
}

func (d document) parse() (parse.Result, error) {
	return parse.Parse(d.Source, parse.Options{Syntax: d.Syntax, URI: d.URI, Language: string(d.DefaultLanguage)})
}

type parseOutput struct {
	GherkinDocument *messages.GherkinDocument `json:"gherkinDocument,omitempty" jsonschema:"the syntax tree, in Cucumber's message format; absent when the document has parse errors"`
	ParseErrors     []*messages.ParseError    `json:"parseErrors" jsonschema:"the document's parse errors, each with its line and column"`
}

func parseTool(_ context.Context, _ *mcp.CallToolRequest, in document) (*mcp.CallToolResult, parseOutput, error) {
	r, err := in.parse()
	if err != nil {
		return nil, parseOutput{}, err
	}
	return nil, parseOutput{GherkinDocument: r.GherkinDocument, ParseErrors: r.ParseErrors}, nil
}

type compileInput struct {
	document
	TagExpression string `json:"tag_expression,omitempty" jsonschema:"a Cucumber tag expression: tags joined with and, or, not and parentheses, e.g. (@ui or @api) and not @wip"`
}

type compileOutput struct {
	Pickles     []*messages.Pickle     `json:"pickles" jsonschema:"the scenarios Cucumber runs, in Cucumber's message format"`
	ParseErrors []*messages.ParseError `json:"parseErrors" jsonschema:"the document's parse errors, each with its line and column"`
}

func compileTool(_ context.Context, _ *mcp.CallToolRequest, in compileInput) (*mcp.CallToolResult, compileOutput, error) {
	matches := func([]string) bool { return true }
	if in.TagExpression != "" {
		expr, err := tagexpressions.Parse(in.TagExpression)
		if err != nil {
			return nil, compileOutput{}, fmt.Errorf("tag_expression is not a valid Cucumber tag expression: %w", err)
		}
		matches = expr.Evaluate
	}
	r, err := in.parse()
	if err != nil {
		return nil, compileOutput{}, err
	}
	out := compileOutput{Pickles: []*messages.Pickle{}, ParseErrors: r.ParseErrors}
	for _, p := range r.Pickles {
		var tags []string
		for _, t := range p.Tags {
			tags = append(tags, t.Name)
		}
		if matches(tags) {
			out.Pickles = append(out.Pickles, p)
		}
	}
	return nil, out, nil
}

type validateInput struct {
	Source          string         `json:"source" jsonschema:"the Gherkin document, or the Markdown document for markdown_code_blocks"`
	Syntax          validateSyntax `json:"syntax,omitempty"`
	DefaultLanguage languageCode   `json:"default_language,omitempty" jsonschema:"language of a document without a '# language:' header, and of every Markdown with Gherkin document"`
	Policy          *check.Policy  `json:"policy,omitempty" jsonschema:"your project's own rules, checked on each Feature's tags and scenarios"`
}

type validateOutput struct {
	Valid        bool            `json:"valid" jsonschema:"true when there are no errors"`
	ErrorCount   int             `json:"errorCount"`
	WarningCount int             `json:"warningCount"`
	Documents    int             `json:"documents" jsonschema:"Gherkin documents checked: 1, or the number of code blocks"`
	Problems     []check.Problem `json:"problems"`
}

func validateTool(_ context.Context, _ *mcp.CallToolRequest, in validateInput) (*mcp.CallToolResult, validateOutput, error) {
	var policy check.Policy
	if in.Policy != nil {
		policy = *in.Policy
	}
	lang := string(in.DefaultLanguage)
	problems := []check.Problem{}
	var docs []*messages.GherkinDocument
	if in.Syntax == "markdown_code_blocks" {
		blocks := markdown.CodeBlocks(in.Source)
		newID := (&messages.Incrementing{}).NewId
		var offsets []int64
		for _, b := range blocks {
			r, err := parse.Parse(b.Source, parse.Options{URI: "document.md", Language: lang, NewID: newID})
			if err != nil {
				return nil, validateOutput{}, err
			}
			for _, p := range check.Document(b.Source, parse.Gherkin, r) {
				problems = append(problems, inBlock(p, b))
			}
			docs = append(docs, r.GherkinDocument)
			offsets = append(offsets, int64(b.LineOffset))
		}
		for _, pp := range check.CheckPolicy(docs, policy, offsets) {
			problems = append(problems, inBlock(pp.Problem, blocks[pp.Document]))
		}
		if len(blocks) == 0 {
			problems = append(problems, check.Problem{
				Rule: "no-gherkin-code-blocks", Severity: check.Error, Line: 1, Column: 1, Source: "policy",
				Message: "The Markdown has no ```gherkin code blocks.",
			})
		}
	} else {
		syntax := parse.Syntax(in.Syntax)
		r, err := parse.Parse(in.Source, parse.Options{Syntax: syntax, Language: lang})
		if err != nil {
			return nil, validateOutput{}, err
		}
		docs = []*messages.GherkinDocument{r.GherkinDocument}
		problems = append(problems, check.Document(in.Source, syntax, r)...)
		for _, pp := range check.CheckPolicy(docs, policy, nil) {
			problems = append(problems, pp.Problem)
		}
	}
	slices.SortStableFunc(problems, func(a, b check.Problem) int {
		if d := block(a) - block(b); d != 0 {
			return d
		}
		if a.Line != b.Line {
			return int(a.Line - b.Line)
		}
		return int(a.Column - b.Column)
	})
	out := validateOutput{Documents: len(docs), Problems: problems}
	for _, p := range problems {
		if p.Severity == check.Error {
			out.ErrorCount++
		}
	}
	out.WarningCount = len(problems) - out.ErrorCount
	out.Valid = out.ErrorCount == 0
	return nil, out, nil
}

func inBlock(p check.Problem, b markdown.CodeBlock) check.Problem {
	p.Line += int64(b.LineOffset)
	p.Block = ptr(b.Index)
	return p
}

func block(p check.Problem) int {
	if p.Block == nil {
		return -1
	}
	return *p.Block
}

type extractInput struct {
	Markdown        string       `json:"markdown" jsonschema:"the Markdown document"`
	URI             string       `json:"uri,omitempty" jsonschema:"path of the Markdown document, copied into the returned messages; defaults to document.md"`
	DefaultLanguage languageCode `json:"default_language,omitempty" jsonschema:"language of a block without a '# language:' header"`
}

type extractedBlock struct {
	markdown.CodeBlock
	GherkinDocument *messages.GherkinDocument `json:"gherkinDocument,omitempty" jsonschema:"the block's syntax tree; absent when it has parse errors"`
	ParseErrors     []*messages.ParseError    `json:"parseErrors" jsonschema:"the block's parse errors; lines count from the block's first line"`
}

type extractOutput struct {
	Blocks []extractedBlock `json:"blocks"`
}

func extractTool(_ context.Context, _ *mcp.CallToolRequest, in extractInput) (*mcp.CallToolResult, extractOutput, error) {
	uri := in.URI
	if uri == "" {
		uri = "document.md"
	}
	newID := (&messages.Incrementing{}).NewId
	out := extractOutput{Blocks: []extractedBlock{}}
	for _, b := range markdown.CodeBlocks(in.Markdown) {
		r, err := parse.Parse(b.Source, parse.Options{URI: uri, Language: string(in.DefaultLanguage), NewID: newID})
		if err != nil {
			return nil, extractOutput{}, err
		}
		out.Blocks = append(out.Blocks, extractedBlock{CodeBlock: b, GherkinDocument: r.GherkinDocument, ParseErrors: r.ParseErrors})
	}
	return nil, out, nil
}

type languagesInput struct {
	Language languageFilter `json:"language,omitempty" jsonschema:"a language code, e.g. fr, for its keywords"`
}

type keywords struct {
	Feature         []string `json:"feature"`
	Rule            []string `json:"rule"`
	Background      []string `json:"background"`
	Scenario        []string `json:"scenario"`
	ScenarioOutline []string `json:"scenarioOutline"`
	Examples        []string `json:"examples"`
	Given           []string `json:"given"`
	When            []string `json:"when"`
	Then            []string `json:"then"`
	And             []string `json:"and"`
	But             []string `json:"but"`
}

type language struct {
	Code     string    `json:"code"`
	Name     string    `json:"name"`
	Native   string    `json:"native"`
	Keywords *keywords `json:"keywords,omitempty" jsonschema:"present when language is given; step keywords keep their trailing space, as Gherkin matches them"`
}

type languagesOutput struct {
	Languages []language `json:"languages"`
}

func languagesTool(_ context.Context, _ *mcp.CallToolRequest, in languagesInput) (*mcp.CallToolResult, languagesOutput, error) {
	out := languagesOutput{Languages: []language{}}
	for _, d := range parse.Languages() {
		if in.Language != "" && d.Language != string(in.Language) {
			continue
		}
		l := language{Code: d.Language, Name: d.Name, Native: d.Native}
		if in.Language != "" {
			k := d.Keywords
			l.Keywords = &keywords{k["feature"], k["rule"], k["background"], k["scenario"], k["scenarioOutline"], k["examples"], k["given"], k["when"], k["then"], k["and"], k["but"]}
		}
		out.Languages = append(out.Languages, l)
	}
	return nil, out, nil
}

// undeclared are the methods of the capabilities this server does not
// declare. The SDK answers some of them anyway (prompts/list and
// resources/list with empty lists, logging/setLevel for 2025 clients); a
// server answers a method of a capability it did not declare with Method not
// found.
var undeclared = []string{
	"prompts/list", "prompts/get",
	"resources/list", "resources/read", "resources/templates/list", "resources/subscribe", "resources/unsubscribe",
	"completion/complete", "logging/setLevel",
}

func onlyTools(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if slices.Contains(undeclared, method) {
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeMethodNotFound, Message: fmt.Sprintf("Method not found: %s (this server has tools only)", method)}
		}
		return next(ctx, method, req)
	}
}

// rateLimit bounds tool calls to perMinute across the server. A call over
// the bound is a tool error that says when to retry.
func rateLimit(perMinute int) mcp.Middleware {
	limiter := rate.NewLimiter(rate.Every(time.Minute/time.Duration(perMinute)), perMinute)
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method != "tools/call" {
				return next(ctx, method, req)
			}
			r := limiter.Reserve()
			if d := r.Delay(); d > 0 {
				r.Cancel()
				res := &mcp.CallToolResult{}
				res.SetError(fmt.Errorf("rate limit exceeded: this server accepts %d tool calls a minute; retry in %d s", perMinute, int(math.Ceil(d.Seconds()))))
				return res, nil
			}
			return next(ctx, method, req)
		}
	}
}
