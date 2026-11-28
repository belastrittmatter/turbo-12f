package intake

import (
	"testing"

	adapter "github.com/huyle-gradion/turbo-12f/internal/adapters/intake"
)

func TestHTMLToMarkdownDoesWhatPythonsHTMLParserDid(t *testing.T) {
	t.Parallel()
	for _, tc := range htmlCases {
		if got := adapter.HTMLToMarkdown(tc.in); got != tc.want {
			t.Errorf("%s\n  in:   %q\n  got:  %q\n  want: %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestAnHTMLDescriptionBecomesTheMarkdownSpecCheckReads(t *testing.T) {
	t.Parallel()
	html := "<body>Greeting is wrong.<h2>Acceptance criteria</h2><ul><li>works</li><li>also &amp; more</li></ul>" +
		"Touches: a.py, ./b/c.go<h2>Open questions</h2>None.<br></body>"
	fields, refusals, _ := adapter.SpecCheck(adapter.HTMLToMarkdown(html), "as", true)
	if len(refusals) != 0 {
		t.Fatalf("refusals %v", refusals)
	}
	equal(t, fields.Criteria, []string{"works", "also & more"}, "criteria")
	equal(t, fields.Touches, []string{"a.py", "b/c.go"}, "touches")
}

func TestAnHTMLCommentInADescriptionIsRefused(t *testing.T) {
	t.Parallel()
	// A comment would hide text from the page; the converter writes it out as a marker the
	// body check refuses. Every kind of comment HTMLParser reports counts.
	for _, html := range []string{"<!-- x -->", "<!-->", "<!x>", "</ x>", "<!-- never closed"} {
		body := adapter.HTMLToMarkdown("<h2>Acceptance criteria</h2><ul><li>a</li></ul>Touches: a.py" + html)
		_, refusals, _ := adapter.SpecCheck(body, "as", true)
		if len(refusals) != 1 || refusals[0] != "the body contains an HTML comment, so intake cannot be sure what the page shows" {
			t.Errorf("%q: refusals %v from %q", html, refusals, body)
		}
	}
}
