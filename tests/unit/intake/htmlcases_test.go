package intake

// htmlCases come from Python's html.parser.HTMLParser driven by the factory's _Markdown
// handlers (Python 3.14): input, and the text it produced. Deliberate differences from
// Python: an inline end tag (code, strong, em, a…) no longer ends the line, and code is
// written in backticks; the cases that show it say so.
var htmlCases = []struct{ name, in, want string }{
	{"a list", "<body>Greeting is wrong.<h2>Acceptance criteria</h2><ul><li>greet('Ana') returns 'Hello, Ana!'</li><li>greet() returns 'Hello, world!'</li></ul>Touches: greet.py</body>", "\nGreeting is wrong.\n## Acceptance criteria\n\n\n- greet('Ana') returns 'Hello, Ana!'\n\n- greet() returns 'Hello, world!'\n\nTouches: greet.py\n"},
	{"tag names are case-insensitive", "<BODY><H2>T</H2><UL><LI>x</LI ></UL></BODY>", "\n\n## T\n\n\n- x\n\n\n"},
	{"every heading level but not h7 or hr", "<h1>1</h1><h2>2</h2><h3>3</h3><h4>4</h4><h5>5</h5><h6>6</h6><h7>7</h7><hr>8", "\n## 1\n\n## 2\n\n## 3\n\n## 4\n\n## 5\n\n## 6\n7\n8"},
	{"blocks start a line, inline tags stay in it", "<p>a</p><div>b</div><ol><li>c</li></ol><pre>d</pre><blockquote>e</blockquote>f<strong>g</strong>h<br>i", "\na\n\nb\n\n\n- c\n\n\nd\n\ne\nfgh\ni"},
	{"code stays in its list item, in backticks (Python cut the item at </code>)", "<h2>Acceptance criteria</h2><ul><li>when run with <code>version</code>, then it prints <code>t12 0.3.0-dev</code> and exits 0.</li></ul>", "\n## Acceptance criteria\n\n\n- when run with `version`, then it prints `t12 0.3.0-dev` and exits 0.\n\n"},
	{"self-closing tags open and close", "a<br/>b<br />c<hr/>d<li/>e", "a\n\nb\n\nc\nd\n- \ne"},
	{"unclosed tags are left open", "<p>one<p>two<ul><li>three", "\none\ntwo\n\n- three"},
	{"attributes are ignored, even with a > in quotes", "<a title=\"a>b\" href='x>y' data-x=1 hidden>link</a><li data-checked=\"true\" class=c>item</li>", "link\n- item\n"},
	{"a quote without its end gives back a blank", "<a b= \"c>d</a>e", "de"},
	{"a quote with no end after = drops the tag", "x<a href=\"unterminated>y", "x"},
	{"slashes inside a tag", "<a / href=x/>y<p/ >z", "y\nz"},
	{"named references", "&amp; &lt; &gt; &quot; &apos; &copy; &copy &notit; &hellip &hellip; &unknown; &AMP &ampx", "& < > \" ' © © ¬it; &hellip … &unknown; & &x"},
	{"numeric references", "&#39; &#x27; &#X41; &#65 &#128; &#0; &#13; &#11; &#127; &#xD800; &#x110000; &#99999999999999; &#xfdd0; &#xFFFE; &#; &#x; &#xZ; &", "' ' A A € � \r   � � �   &#; &#x; &#xZ; &"},
	{"a reference at the very end", "tom &amp", "tom &"},
	{"comments of every shape", "a<!-- c -->b<!--->c<!-->d<!---->e<!-- x --!>f<!-- x -- >g", "a\n<!--\nb\n<!--\nc\n<!--\nd\n<!--\ne\n<!--\nf\n<!--\n"},
	{"an open comment is a comment", "a<!-- never closed", "a\n<!--\n"},
	{"bogus comments and declarations", "<!DOCTYPE html><p>a<!x y>b<![CDATA[c]]>d<?xml version?>e</ x>f</>g", "\na\n<!--\nbde\n<!--\nfg"},
	{"a declaration left open", "a<!DOCTYPE html", "a"},
	{"raw text elements", "<script>if (a<b && c) {</script>x<style>p > q {}</style>y<xmp><b></xmp>z", "if (a<b && c) {\nxp > q {}\ny<b>\nz"},
	{"title and textarea decode references", "<title>a &amp; b <b></title>c<textarea>&lt;i&gt;</textarea>d", "a & b <b>\nc<i>\nd"},
	{"a raw text element that never ends", "<script>1 &amp; <b>2", "1 &amp; <b>2"},
	{"plaintext swallows the rest", "a<plaintext><b>&amp;", "a<b>&amp;"},
	{"a script end tag in other letters", "<SCRIPT>x</ScRiPt >y", "x\ny"},
	{"a lone < is text", "a < b <3 c<", "a < b <3 c<"},
	{"a start tag left open is dropped", "ok<a href=\"x\"", "ok"},
	{"an end tag left open is dropped", "ok</p", "ok"},
	{"a lone </ at the end is text", "ok</", "ok</"},
	{"an end tag with attributes", "<p>a</p class=\"x\">b", "\na\nb"},
	{"whitespace in a tag name position", "<li\n>x<LI\t>y", "\n- x\n- y"},
	{"non-ASCII text and names", "<p>é😀</p><é>x</é>", "\né😀\n<é>x\n<!--\n"},
	{"a second comment keeps its own line", "<ul><li>a<!-- x --></li></ul>", "\n\n- a\n<!--\n\n\n"},
	{"tag-like text with a non-letter after <", "1<2>3 <-> <_a>", "1<2>3 <-> <_a>"},
}
