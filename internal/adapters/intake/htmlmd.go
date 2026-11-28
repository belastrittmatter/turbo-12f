package intake

import (
	"fmt"
	"html"
	"strconv"
	"strings"
	"unicode/utf8"
)

// HTMLToMarkdown is an Asana rich-text description (`html_notes`) as the markdown an issue
// body would be: a list item is "- ", a heading "## ", a block starts a line, every end
// tag but an inline one ends one, `<code>` becomes backticks, a comment becomes a line of its
// own that spec_check then refuses.
//
// The Python adapter fed the text to html.parser.HTMLParser (convert_charrefs=True) and
// then closed it. Go's standard library has no HTML tokenizer, so this one repeats what
// that parser does, on the whole text with the end of input known: tag and attribute
// scanning with its regular expressions, the end tag of a RAWTEXT or RCDATA element, comments,
// declarations and processing instructions, a construct left open at the end, and
// html.unescape for the text. Attributes are scanned (they decide where a tag ends) and
// dropped.
func HTMLToMarkdown(src string) string {
	p := htmlParser{src: src}
	p.run()
	return p.out.String()
}

var blockTags = map[string]bool{"p": true, "div": true, "ul": true, "ol": true, "br": true, "pre": true, "blockquote": true, "body": true}

type htmlParser struct {
	src string
	out strings.Builder
	// cdata is the element whose text is raw until its end tag; escapable says whether
	// character references are still decoded in it (title and textarea).
	cdata     string
	escapable bool
}

// inlineTags are Asana's rich-text formatting: they stay inside the line they are in. Python's
// adapter ended a line at every end tag, so a criterion stopped at its first `</code>`.
var inlineTags = map[string]bool{"code": true, "strong": true, "em": true, "b": true, "i": true,
	"u": true, "s": true, "a": true, "span": true}

func (p *htmlParser) startTag(tag string) {
	switch {
	case tag == "li":
		p.out.WriteString("\n- ")
	case len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6':
		p.out.WriteString("\n## ")
	case blockTags[tag]:
		p.out.WriteString("\n")
	case tag == "code":
		p.out.WriteString("`")
	}
}

func (p *htmlParser) endTag(tag string) {
	switch {
	case tag == "code":
		p.out.WriteString("`")
	case !inlineTags[tag]:
		p.out.WriteString("\n")
	}
}
func (p *htmlParser) comment() { p.out.WriteString("\n<!--\n") }

func (p *htmlParser) text(s string) {
	if p.escapable {
		s = unescape(s)
	}
	p.out.WriteString(s)
}

func isSpace(c byte) bool  { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// tagName is [a-zA-Z][^\t\n\r\f />]*: the end of the name that starts at p.
func tagNameEnd(s string, p int) int {
	p++
	for p < len(s) && !isSpace(s[p]) && s[p] != '/' && s[p] != '>' {
		p++
	}
	return p
}

// skipBlanks is (?:[\t\n\r\f ]|/(?!>))*, the blanks after a tag name or an attribute, in
// which a slash that ends the tag ("/>") is not taken.
func skipBlanks(s string, p int) int {
	for p < len(s) {
		if isSpace(s[p]) || s[p] == '/' && !(p+1 < len(s) && s[p+1] == '>') {
			p++
			continue
		}
		break
	}
	return p
}

// attrValue is the optional `[ws]*=[ws]*value` after an attribute name that ends at p, and
// the end of what it matched. A quoted value needs its closing quote; when it has none the
// regular expression gives back a blank before the value and matches an empty bare value.
func attrValue(s string, p int) (int, bool) {
	for p < len(s) && isSpace(s[p]) {
		p++
	}
	if p >= len(s) || s[p] != '=' {
		return 0, false
	}
	p++
	valueAt := p
	for valueAt < len(s) && isSpace(s[valueAt]) {
		valueAt++
	}
	if valueAt < len(s) && (s[valueAt] == '\'' || s[valueAt] == '"') {
		if end := strings.IndexByte(s[valueAt+1:], s[valueAt]); end >= 0 {
			return valueAt + 1 + end + 1, true
		}
		if valueAt > p {
			return valueAt - 1, true
		}
		return 0, false
	}
	for valueAt < len(s) && s[valueAt] != '>' && !isSpace(s[valueAt]) {
		valueAt++
	}
	return valueAt, true
}

// attribute is one attribute at p: a name that follows a blank, a slash or a quote, an
// optional value, then blanks. locate is the scan that finds where the tag ends, whose
// blanks include every slash; otherwise it is the scan that reads the attributes.
func attribute(s string, p int, locate bool) (int, bool) {
	if p >= len(s) || p == 0 || !(isSpace(s[p-1]) || s[p-1] == '/' || s[p-1] == '\'' || s[p-1] == '"') {
		return 0, false
	}
	if isSpace(s[p]) || s[p] == '/' || s[p] == '>' {
		return 0, false
	}
	p++
	for p < len(s) && !isSpace(s[p]) && s[p] != '/' && s[p] != '=' && s[p] != '>' {
		p++
	}
	if end, ok := attrValue(s, p); ok {
		p = end
	}
	if locate {
		for p < len(s) && (isSpace(s[p]) || s[p] == '/') {
			p++
		}
		return p, true
	}
	return skipBlanks(s, p), true
}

// locateTagEnd is where the tag whose name starts at p ends (after its ">" when it has
// one): the regular expression HTMLParser calls locatetagend.
func locateTagEnd(s string, p int) int {
	p = tagNameEnd(s, p)
	for p < len(s) && (isSpace(s[p]) || s[p] == '/') {
		p++
	}
	for {
		end, ok := attribute(s, p, true)
		if !ok {
			break
		}
		p = end
	}
	if p < len(s) && s[p] == '>' {
		p++
	}
	return p
}

func startTagOpen(s string, i int) bool { return i+1 < len(s) && s[i] == '<' && isLetter(s[i+1]) }
func endTagOpen(s string, i int) bool {
	return i+2 < len(s) && s[i] == '<' && s[i+1] == '/' && isLetter(s[i+2])
}

// parseStartTag handles the start tag at i and returns where it ends, -1 when it is not closed.
func (p *htmlParser) parseStartTag(i int) int {
	s := p.src
	end := locateTagEnd(s, i+1)
	if s[end-1] != '>' {
		return -1
	}
	nameEnd := tagNameEnd(s, i+1)
	tag := lower(s[i+1 : nameEnd])
	k := skipBlanks(s, nameEnd)
	for k < end {
		next, ok := attribute(s, k, false)
		if !ok {
			break
		}
		k = next
	}
	rest := ""
	if k <= end {
		rest = pyStrip(s[k:end])
	}
	if rest != ">" && rest != "/>" {
		p.text(s[i:end])
		return end
	}
	p.startTag(tag)
	if strings.HasSuffix(rest, "/>") {
		p.endTag(tag)
		return end
	}
	switch tag {
	case "script", "style", "xmp", "iframe", "noembed", "noframes", "plaintext":
		p.cdata, p.escapable = tag, false
	case "textarea", "title":
		p.cdata, p.escapable = tag, true
	}
	return end
}

// lower is Python's str.lower() for a tag name; the one letter whose lowercase is two
// characters is İ.
func lower(s string) string {
	return strings.ToLower(strings.ReplaceAll(s, "İ", "i\u0307"))
}

func (p *htmlParser) parseEndTag(i int) int {
	s := p.src
	if strings.IndexByte(s[i+2:], '>') < 0 {
		return -1
	}
	if !endTagOpen(s, i) {
		if s[i+2] == '>' {
			return i + 3
		}
		return p.parseBogusComment(i)
	}
	end := locateTagEnd(s, i+2)
	if s[end-1] != '>' {
		return -1
	}
	p.endTag(lower(s[i+2 : tagNameEnd(s, i+2)]))
	p.cdata, p.escapable = "", true
	return end
}

func (p *htmlParser) parseBogusComment(i int) int {
	pos := strings.IndexByte(p.src[i+2:], '>')
	if pos < 0 {
		return -1
	}
	p.comment()
	return i + 2 + pos + 1
}

// parseComment is `<!--` ... `-->`: a ">" or "->" right after the opener closes an empty
// comment; otherwise the first "-->" or "--!>" does.
func (p *htmlParser) parseComment(i int) int {
	s := p.src
	at := i + 4
	switch {
	case at < len(s) && s[at] == '>':
		p.comment()
		return at + 1
	case strings.HasPrefix(s[at:], "->"):
		p.comment()
		return at + 2
	}
	for q := at; q+2 < len(s); q++ {
		if s[q] != '-' || s[q+1] != '-' {
			continue
		}
		if s[q+2] == '>' {
			p.comment()
			return q + 3
		}
		if strings.HasPrefix(s[q+2:], "!>") {
			p.comment()
			return q + 4
		}
	}
	return -1
}

func isDoctype(s string, i int) bool {
	return len(s) >= i+9 && strings.ToLower(s[i:i+9]) == "<!doctype"
}

// parseDeclaration is `<!` that does not open a comment: a CDATA section and a doctype are
// skipped, anything else is a bogus comment.
func (p *htmlParser) parseDeclaration(i int) int {
	s := p.src
	switch {
	case strings.HasPrefix(s[i:], "<![CDATA["):
		end := strings.Index(s[i+9:], "]]>")
		if end < 0 {
			return -1
		}
		return i + 9 + end + 3
	case isDoctype(s, i):
		end := strings.IndexByte(s[i+9:], '>')
		if end < 0 {
			return -1
		}
		return i + 9 + end + 1
	}
	return p.parseBogusComment(i)
}

// cdataEnd is where `</elem` followed by a blank, a slash or ">" first occurs at or after i.
func cdataEnd(s string, i int, elem string) int {
	for ; i+2+len(elem) < len(s); i++ {
		if s[i] != '<' || s[i+1] != '/' || !strings.EqualFold(s[i+2:i+2+len(elem)], elem) {
			continue
		}
		if c := s[i+2+len(elem)]; isSpace(c) || c == '/' || c == '>' {
			return i
		}
	}
	return -1
}

func (p *htmlParser) run() {
	s := p.src
	p.escapable = true
	n := len(s)
	i := 0
	for i < n {
		var j int
		switch {
		case p.cdata == "":
			if j = strings.IndexByte(s[i:], '<'); j < 0 {
				j = n
			} else {
				j += i
			}
		case p.cdata == "plaintext":
			j = n
		default:
			if j = cdataEnd(s, i, p.cdata); j < 0 {
				p.finish(i)
				return
			}
		}
		if i < j {
			p.text(s[i:j])
		}
		i = j
		if i == n {
			break
		}
		var k int
		switch {
		case startTagOpen(s, i):
			k = p.parseStartTag(i)
		case strings.HasPrefix(s[i:], "</"):
			k = p.parseEndTag(i)
		case strings.HasPrefix(s[i:], "<!--"):
			k = p.parseComment(i)
		case strings.HasPrefix(s[i:], "<?"):
			k = -1
			if end := strings.IndexByte(s[i+2:], '>'); end >= 0 {
				k = i + 2 + end + 1
			}
		case strings.HasPrefix(s[i:], "<!"):
			k = p.parseDeclaration(i)
		default:
			p.out.WriteString("<")
			k = i + 1
		}
		if k < 0 {
			p.unclosed(i)
			k = n
		}
		i = k
	}
	p.finish(i)
}

// finish is the text left when nothing more can be parsed.
func (p *htmlParser) finish(i int) {
	if i < len(p.src) {
		p.text(p.src[i:])
	}
}

// unclosed is what the parser does at the end of input with a construct that never closed:
// an open start or end tag is dropped, a comment or bogus comment is reported, a lone "</"
// is text, a declaration or instruction is skipped.
func (p *htmlParser) unclosed(i int) {
	s := p.src
	switch {
	case startTagOpen(s, i):
	case strings.HasPrefix(s[i:], "</"):
		if i+2 == len(s) {
			p.out.WriteString("</")
		} else if !endTagOpen(s, i) {
			p.comment()
		}
	case strings.HasPrefix(s[i:], "<!--"):
		p.comment()
	case strings.HasPrefix(s[i:], "<![CDATA["), isDoctype(s, i), strings.HasPrefix(s[i:], "<?"):
	default:
		p.comment()
	}
}

// unescape is Python's html.unescape. Named references go through Go's html package, which
// has the same HTML5 table and the same longest-legacy-name rule; numeric references are
// resolved here, because Python drops some code points and Go keeps them.
func unescape(s string) string {
	if !strings.Contains(s, "&") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] != '&' {
			b.WriteByte(s[i])
			i++
			continue
		}
		if i+1 < len(s) && s[i+1] == '#' {
			j, base := i+2, 10
			if j < len(s) && (s[j] == 'x' || s[j] == 'X') {
				j, base = j+1, 16
			}
			start := j
			for j < len(s) && isDigit(s[j], base) {
				j++
			}
			if j == start {
				b.WriteByte('&')
				i++
				continue
			}
			digits := s[start:j]
			if j < len(s) && s[j] == ';' {
				j++
			}
			b.WriteString(numericRef(digits, base))
			i = j
			continue
		}
		j, count := i+1, 0
		for j < len(s) && count < 32 {
			r, size := utf8.DecodeRuneInString(s[j:])
			if strings.ContainsRune("\t\n\f <&#;", r) {
				break
			}
			j += size
			count++
		}
		if j == i+1 {
			b.WriteByte('&')
			i++
			continue
		}
		if j < len(s) && s[j] == ';' {
			j++
		}
		b.WriteString(html.UnescapeString(s[i:j]))
		i = j
	}
	return b.String()
}

func isDigit(c byte, base int) bool {
	return c >= '0' && c <= '9' || base == 16 && (c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F')
}

func numericRef(digits string, base int) string {
	num, err := strconv.ParseUint(digits, base, 32)
	switch {
	case err != nil || num > 0x10FFFF || num >= 0xD800 && num <= 0xDFFF || num == 0:
		return "\ufffd"
	case num == 0x0d:
		return "\r"
	case num >= 0x80 && num <= 0x9f:
		return html.UnescapeString(fmt.Sprintf("&#%d;", num)) // windows-1252, as Python's table
	case num >= 1 && num <= 8, num == 0x0b, num >= 0x0e && num <= 0x1f, num == 0x7f,
		num >= 0xfdd0 && num <= 0xfdef, num&0xfffe == 0xfffe:
		return ""
	}
	return string(rune(num))
}
