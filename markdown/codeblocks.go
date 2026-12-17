package markdown

import (
	"bytes"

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

// CodeBlocks finds the fenced code blocks whose info string's first word is
// gherkin, in any case (```gherkin or ~~~Gherkin), as CommonMark parses
// them: blocks in lists and block quotes count, and indented code blocks and
// fences inside other code blocks do not.
func CodeBlocks(markdown string) []CodeBlock {
	source := []byte(markdown)
	doc := goldmark.DefaultParser().Parse(text.NewReader(source))
	var blocks []CodeBlock
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		fence, ok := n.(*ast.FencedCodeBlock)
		if !entering || !ok || !bytes.EqualFold(fence.Language(source), []byte("gherkin")) {
			return ast.WalkContinue, nil
		}
		line := bytes.Count(source[:fence.Pos()], []byte("\n")) + 1
		blocks = append(blocks, CodeBlock{
			Index:      len(blocks),
			FenceLine:  line,
			LineOffset: line,
			Source:     string(fence.Lines().Value(source)),
		})
		return ast.WalkSkipChildren, nil
	})
	return blocks
}
