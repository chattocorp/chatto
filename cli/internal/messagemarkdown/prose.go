// Package messagemarkdown finds plain text in Chatto message Markdown.
package messagemarkdown

import (
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

var messageParser = parser.NewParser(
	// The frontend disables setext headings and thematic breaks, so a "---"
	// line cannot end a blockquote there.
	parser.WithBlockParsers(
		util.Prioritized(parser.NewListParser(), 300),
		util.Prioritized(parser.NewListItemParser(), 400),
		util.Prioritized(parser.NewCodeBlockParser(), 500),
		util.Prioritized(parser.NewATXHeadingParser(), 600),
		util.Prioritized(parser.NewFencedCodeBlockParser(), 700),
		util.Prioritized(parser.NewBlockquoteParser(), 800),
		util.Prioritized(parser.NewParagraphParser(), 1000),
	),
	parser.WithInlineParsers(
		util.Prioritized(parser.NewCodeSpanParser(), 100),
		util.Prioritized(parser.NewLinkParser(), 200),
		util.Prioritized(parser.NewAutoLinkParser(), 300),
		util.Prioritized(parser.NewEmphasisParser(), 500),
	),
	// The frontend disables link reference definitions, so the parser has no
	// paragraph transformers that would turn those definitions into links.
)

// WalkPlainText calls visit with byte offsets in source order for each
// contiguous text run outside code, blockquotes, and links. Formatting
// delimiters end a run. Adjacent plain text nodes stay in the same run.
func WalkPlainText(source []byte, visit func(start, stop int)) {
	walkText(source, visit, false)
}

// WalkEmojiText includes quotes and explicit link labels, but excludes code and destinations.
func WalkEmojiText(source []byte, visit func(start, stop int)) {
	walkText(source, visit, true)
}
func walkText(source []byte, visit func(start, stop int), emoji bool) {
	runStart, runStop := -1, -1
	flush := func() {
		if runStart >= 0 {
			visit(runStart, runStop)
		}
		runStart, runStop = -1, -1
	}
	_ = ast.Walk(messageParser.Parse(text.NewReader(source)), func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		switch node.Kind() {
		case ast.KindText:
			if entering {
				segment := node.(*ast.Text).Segment
				if segment.Start != runStop {
					flush()
					runStart = segment.Start
				}
				runStop = segment.Stop
			}
			return ast.WalkContinue, nil
		// The frontend treats image syntax as "!" followed by a link.
		case ast.KindBlockquote, ast.KindLink, ast.KindImage:
			if emoji {
				flush()
				return ast.WalkContinue, nil
			}
			fallthrough
		case ast.KindCodeBlock, ast.KindFencedCodeBlock, ast.KindCodeSpan, ast.KindAutoLink:
			flush()
			return ast.WalkSkipChildren, nil
		default:
			flush()
			return ast.WalkContinue, nil
		}
	})
	flush()
}
