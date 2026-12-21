package web

import (
	"bytes"
	"html/template"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/fipni-app/fipni/internal/links"
)

// markdown shows page text as internal/links reads it (GitHub's flavour),
// with goldmark's safe defaults: HTML written in a page is left out, and so
// are links such as javascript:, so a page can never run anything here. The
// page's Content-Security-Policy would stop a script anyway.
var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(
		parser.WithAutoHeadingID(), // so a link to /page#section lands there
		parser.WithASTTransformers(util.Prioritized(pageLinks{}, 1000)),
	),
)

// pageLinks sends links to pages, such as [plan](/garden/plan), to the web
// page's own view of that page, by the same rule Fipni uses everywhere to
// find them. Other links are left as written.
type pageLinks struct{}

func (pageLinks) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if link, ok := n.(*ast.Link); ok && entering {
			if l, ok := links.PageAddress(link.Destination); ok {
				address := pagePath + links.EscapePath(l.Path)
				if l.Section != "" {
					address += "#" + l.Section
				}
				link.Destination = []byte(address)
			}
		}
		return ast.WalkContinue, nil
	})
}

// render turns page text into HTML that is safe to show as it is.
func render(content string) (template.HTML, error) {
	var out bytes.Buffer
	if err := markdown.Convert([]byte(content), &out); err != nil {
		return "", err
	}
	return template.HTML(out.String()), nil // goldmark escaped it: nothing raw is let through
}
