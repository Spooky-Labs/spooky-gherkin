package markdown

import (
	"bytes"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// CodeBlock is one fenced code block tagged gherkin in a Markdown document.
type CodeBlock struct {
	// Index is the block's position among the document's gherkin blocks,
	// from 0.
	Index int `json:"index" jsonschema:"position among the gherkin code blocks, from 0"`
	// FenceLine is the Markdown line of the block's opening fence, from 1.
	FenceLine int `json:"fenceLine" jsonschema:"Markdown line of the opening fence, from 1"`
	// LineOffset turns a line of Source into a Markdown line: line n of
	// Source is Markdown line n + LineOffset.
	LineOffset int `json:"lineOffset" jsonschema:"add to a line of source for its Markdown line"`
	// Source is the block's content, less any list or block quote
	// indentation: one Gherkin document.
	Source string `json:"source" jsonschema:"the block's content: one Gherkin document"`
}

// Fence is one fenced code block of a Markdown document, of any language.
type Fence struct {
	// Index is the block's position among all the document's fenced
	// blocks, from 0.
	Index int `json:"index"`
	// FenceLine is the Markdown line of the opening fence, from 1.
	FenceLine int `json:"fenceLine"`
	// LineOffset turns a line of Source into a Markdown line: line n of
	// Source is Markdown line n + LineOffset.
	LineOffset int `json:"lineOffset"`
	// Language is the info string's first word, lower-cased: "" for a
	// fence with no info string.
	Language string `json:"language"`
	// Info is the rest of the info string, trimmed, as written.
	Info string `json:"info"`
	// Source is the block's content, less any list or block quote
	// indentation.
	Source string `json:"source"`
}

// Fences finds the fenced code blocks of a Markdown document in document
// order, as CommonMark parses them: blocks in lists and block quotes count,
// and indented code blocks and fences inside other code blocks do not.
func Fences(markdown string) []Fence {
	source := []byte(markdown)
	doc := goldmark.DefaultParser().Parse(text.NewReader(source))
	var fences []Fence
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		fence, ok := n.(*ast.FencedCodeBlock)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		var language, info string
		if fence.Info != nil {
			words := strings.Fields(string(fence.Info.Segment.Value(source)))
			if len(words) > 0 {
				language = strings.ToLower(words[0])
				info = strings.Join(words[1:], " ")
			}
		}
		line := bytes.Count(source[:fence.Pos()], []byte("\n")) + 1
		fences = append(fences, Fence{
			Index:      len(fences),
			FenceLine:  line,
			LineOffset: line,
			Language:   language,
			Info:       info,
			Source:     string(fence.Lines().Value(source)),
		})
		return ast.WalkSkipChildren, nil
	})
	return fences
}

// CodeBlocks finds the fenced code blocks whose info string's first word is
// gherkin, in any case (```gherkin or ~~~Gherkin), as Fences finds them.
func CodeBlocks(markdown string) []CodeBlock {
	var blocks []CodeBlock
	for _, f := range Fences(markdown) {
		if f.Language != "gherkin" {
			continue
		}
		blocks = append(blocks, CodeBlock{
			Index:      len(blocks),
			FenceLine:  f.FenceLine,
			LineOffset: f.LineOffset,
			Source:     f.Source,
		})
	}
	return blocks
}
