package engineer

import (
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

type Lang int

const (
	LangNone Lang = iota
	LangJS
	LangGo
	LangCSS
	LangSCSS
	LangPython
	LangRust
)

func LangOf(path string) Lang {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts":
		return LangJS
	case ".go":
		return LangGo
	case ".css":
		return LangCSS
	case ".scss", ".less":
		return LangSCSS
	case ".py", ".pyi":
		return LangPython
	case ".rs":
		return LangRust
	}
	return LangNone
}

type Comment struct {
	Line, EndLine int
	Text          string
	Block         bool
	Leading       bool
}

func Comments(lang Lang, src string) []Comment {
	l := &lexer{lang: lang, src: src, line: 1}
	if strings.HasPrefix(src, "#!") {
		l.skipLine()
	}
	l.code(false)
	return l.out
}

type lexer struct {
	lang     Lang
	src      string
	pos      int
	line     int
	codeSeen bool
	out      []Comment
	last     byte
	lastWord string
}

func (l *lexer) eof() bool { return l.pos >= len(l.src) }

func (l *lexer) skipLine() {
	for !l.eof() && l.src[l.pos] != '\n' {
		l.pos++
	}
}

func (l *lexer) advance() byte {
	c := l.src[l.pos]
	l.pos++
	if c == '\n' {
		l.line++
	}
	return c
}

func (l *lexer) has(s string) bool { return strings.HasPrefix(l.src[l.pos:], s) }

func (l *lexer) lineComment() int {
	switch l.lang {
	case LangCSS:
		return 0
	case LangPython:
		if l.src[l.pos] == '#' {
			return 1
		}
		return 0
	default:
		if l.has("//") {
			return 2
		}
		return 0
	}
}

func (l *lexer) blockComment() {
	start, from := l.line, l.pos+2
	l.pos += 2
	depth := 1
	for !l.eof() && depth > 0 {
		if l.lang == LangRust && l.has("/*") {
			depth++
			l.pos += 2
			continue
		}
		if l.has("*/") {
			depth--
			if depth == 0 {
				break
			}
			l.pos += 2
			continue
		}
		l.advance()
	}
	text := l.src[from:l.pos]
	if !l.eof() {
		l.pos += 2
	}
	l.out = append(l.out, Comment{Line: start, EndLine: l.line, Text: text, Block: true, Leading: !l.codeSeen})
}

func (l *lexer) comment(markerLen int) {
	start, from := l.line, l.pos+markerLen
	l.skipLine()
	l.out = append(l.out, Comment{Line: start, EndLine: start, Text: l.src[from:l.pos], Leading: !l.codeSeen})
}

func (l *lexer) quoted(q byte) {
	l.pos++
	for !l.eof() {
		c := l.src[l.pos]
		switch {
		case c == '\\':
			l.pos++
			if !l.eof() {
				l.advance()
			}
		case c == q:
			l.pos++
			return
		case c == '\n' && l.lang != LangRust:
			return
		default:
			l.advance()
		}
	}
}

func (l *lexer) rustRawString() bool {
	j := l.pos
	if strings.HasPrefix(l.src[j:], "br") || strings.HasPrefix(l.src[j:], "cr") {
		j += 2
	} else if l.src[j] == 'r' {
		j++
	} else {
		return false
	}
	hashes := 0
	for j < len(l.src) && l.src[j] == '#' {
		hashes++
		j++
	}
	if j >= len(l.src) || l.src[j] != '"' {
		return false
	}
	l.pos = j + 1
	closing := `"` + strings.Repeat("#", hashes)
	for !l.eof() {
		if l.has(closing) {
			l.pos += len(closing)
			return true
		}
		l.advance()
	}
	return true
}

func (l *lexer) rustByteOrCString() bool {
	if (l.src[l.pos] == 'b' || l.src[l.pos] == 'c') && l.pos+1 < len(l.src) && l.src[l.pos+1] == '"' {
		l.pos++
		l.quoted('"')
		return true
	}
	return false
}

func (l *lexer) rustCharOrLifetime() {
	if l.pos+1 >= len(l.src) {
		l.pos++
		return
	}
	if l.src[l.pos+1] == '\\' {
		j := l.pos + 2
		if j < len(l.src) {
			j++
		}
		for j < len(l.src) && l.src[j] != '\n' {
			if l.src[j] == '\'' {
				l.pos = j + 1
				return
			}
			j++
		}
		l.pos++
		return
	}
	_, w := utf8.DecodeRuneInString(l.src[l.pos+1:])
	if w > 0 && l.pos+1+w < len(l.src) && l.src[l.pos+1+w] == '\'' {
		l.pos = l.pos + 1 + w + 1
		return
	}
	l.pos++
}

func isPyPrefix(p string) bool {
	switch strings.ToLower(p) {
	case "", "r", "u", "b", "f", "rf", "fr", "rb", "br":
		return true
	}
	return false
}

func (l *lexer) pyStringStart() bool {
	for plen := 0; plen <= 2 && l.pos+plen < len(l.src); plen++ {
		q := l.src[l.pos+plen]
		if q != '"' && q != '\'' {
			continue
		}
		prefix := l.src[l.pos : l.pos+plen]
		if !isPyPrefix(prefix) {
			return false
		}
		l.pos += plen
		triple := len(l.src)-l.pos >= 3 && l.src[l.pos+1] == q && l.src[l.pos+2] == q
		if triple {
			l.pos += 3
		} else {
			l.pos++
		}
		l.pyStringBody(strings.ContainsAny(prefix, "fF"), q, triple)
		return true
	}
	return false
}

func (l *lexer) pyStringBody(isF bool, q byte, triple bool) {
	delim := string(q)
	if triple {
		delim = strings.Repeat(delim, 3)
	}
	for !l.eof() {
		if l.has(delim) {
			l.pos += len(delim)
			return
		}
		c := l.src[l.pos]
		switch {
		case c == '\\':
			l.pos++
			if !l.eof() {
				l.advance()
			}
		case c == '\n' && !triple:
			return
		case isF && c == '{':
			if l.has("{{") {
				l.pos += 2
				continue
			}
			l.pos++
			l.pyFExpr(triple)
		default:
			l.advance()
		}
	}
}

func (l *lexer) pyFExpr(triple bool) {
	paren, bracket, brace := 0, 0, 1
	formatSpec := false
	for !l.eof() && brace > 0 {
		c := l.src[l.pos]
		if formatSpec {
			switch {
			case c == '{':
				if l.has("{{") {
					l.pos += 2
					continue
				}
				brace++
				l.pos++
			case c == '}':
				brace--
				l.pos++
			case c == '\n' && !triple:
				return
			default:
				l.advance()
			}
			continue
		}
		switch {
		case c == ' ' || c == '\t' || c == '\r':
			l.pos++
		case c == '\n':
			if !triple {
				return
			}
			l.advance()
		case c == '#':
			l.comment(1)
		case l.pyStringStart():
		case c == '\\':
			l.pos++
			if !l.eof() {
				l.advance()
			}
		case c == ':' && !l.has(":=") && paren == 0 && bracket == 0 && brace == 1:
			formatSpec = true
			l.pos++
		case c == '(':
			paren++
			l.pos++
		case c == ')':
			if paren > 0 {
				paren--
			}
			l.pos++
		case c == '[':
			bracket++
			l.pos++
		case c == ']':
			if bracket > 0 {
				bracket--
			}
			l.pos++
		case c == '{':
			brace++
			l.pos++
		case c == '}':
			brace--
			l.pos++
		case isWordByte(c):
			for !l.eof() && isWordByte(l.src[l.pos]) {
				l.pos++
			}
		default:
			l.pos++
		}
	}
}

func (l *lexer) rawString() {
	l.pos++
	for !l.eof() && l.src[l.pos] != '`' {
		l.advance()
	}
	if !l.eof() {
		l.pos++
	}
}

func (l *lexer) template() {
	l.pos++
	for !l.eof() {
		switch c := l.src[l.pos]; {
		case c == '\\':
			l.pos++
			if !l.eof() {
				l.advance()
			}
		case c == '`':
			l.pos++
			return
		case c == '$' && l.has("${"):
			l.pos += 2
			l.code(true)
		default:
			l.advance()
		}
	}
}

func (l *lexer) regexAllowed() bool {
	if l.last == 0 {
		return true
	}
	if strings.IndexByte("(,=:[!&|?{};+-*%<>~^", l.last) >= 0 {
		return true
	}
	switch l.lastWord {
	case "return", "typeof", "case", "do", "else", "in", "of", "void", "delete", "throw", "yield", "await":
		return true
	}
	return false
}

func (l *lexer) regex() {
	l.pos++
	inClass := false
	for !l.eof() {
		c := l.src[l.pos]
		switch {
		case c == '\n':
			return
		case c == '\\':
			l.pos++
			if !l.eof() && l.src[l.pos] != '\n' {
				l.pos++
			}
			continue
		case c == '[':
			inClass = true
		case c == ']':
			inClass = false
		case c == '/' && !inClass:
			l.pos++
			return
		}
		l.pos++
	}
}

func isWordByte(c byte) bool {
	return c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func (l *lexer) code(inTemplate bool) {
	depth := 0
	for !l.eof() {
		c := l.src[l.pos]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			l.advance()
			continue
		case l.lineComment() > 0:
			l.comment(l.lineComment())
			continue
		case l.lang != LangPython && l.has("/*"):
			l.blockComment()
			continue
		case l.lang == LangSCSS && l.has("url("):
			for !l.eof() && l.src[l.pos] != ')' {
				l.advance()
			}
		case l.lang == LangPython && l.pyStringStart():
		case l.lang == LangRust && (l.rustRawString() || l.rustByteOrCString()):
		case l.lang == LangRust && c == '\'':
			l.rustCharOrLifetime()
		case c == '"' || c == '\'':
			l.quoted(c)
		case c == '`' && l.lang == LangJS:
			l.template()
		case c == '`' && l.lang == LangGo:
			l.rawString()
		case c == '/' && l.lang == LangJS && l.regexAllowed():
			l.regex()
		case c == '{':
			depth++
			l.pos++
		case c == '}':
			if inTemplate && depth == 0 {
				l.pos++
				l.codeSeen = true
				return
			}
			depth--
			l.pos++
		case isWordByte(c):
			from := l.pos
			for !l.eof() && isWordByte(l.src[l.pos]) {
				l.pos++
			}
			l.codeSeen = true
			l.lastWord = l.src[from:l.pos]
			l.last = 'a'
			continue
		default:
			l.pos++
		}
		l.codeSeen = true
		l.last, l.lastWord = c, ""
	}
}

var DefaultDirectives = []string{
	"@ts-expect-error", "@ts-ignore", "@ts-nocheck", "@ts-check",
	"eslint-disable", "eslint-enable", "eslint-env", "eslint-",
	"prettier-ignore", "biome-ignore", "oxlint-",
	"istanbul ignore", "c8 ignore", "v8 ignore",
	"@vitest-environment", "@jest-environment", "@jsx", "@refresh", "@vite-ignore",
	"#__PURE__", "@__PURE__", "#__NO_SIDE_EFFECTS__", "@__NO_SIDE_EFFECTS__",
	"/ <reference", "/ <amd-",
	"go:", "nolint", "+build", "lint:ignore", "#nosec",
	"stylelint-disable", "stylelint-enable",
	"sourceMappingURL=", "sourceURL=",
	"noqa", "type: ignore", "pyright:", "mypy:", "pylint:", "ruff:",
	"fmt:", "isort:", "pragma:", "nosec", "coding:", "coding=", "-*-",
}

var licenceRe = regexp.MustCompile(`(?i)\b(copyright|licen[sc]e|spdx-license-identifier)\b`)

func trimMarkers(c Comment) string {
	text := c.Text
	if c.Block {
		lines := strings.Split(text, "\n")
		for i, ln := range lines {
			lines[i] = strings.TrimLeft(strings.TrimSpace(ln), "*!")
		}
		text = strings.Join(lines, "\n")
	}
	return strings.TrimSpace(text)
}

// Go writes its directives without a space (`//go:build`), so a leading space is optional.
func IsDirective(c Comment, extra []string) bool {
	text := trimMarkers(c)
	if c.Leading && licenceRe.MatchString(text) {
		return true
	}
	for _, list := range [][]string{DefaultDirectives, extra} {
		for _, d := range list {
			if d != "" && strings.HasPrefix(text, d) {
				return true
			}
		}
	}
	return false
}

type CommentHit struct {
	Path string
	Line int
	Text string
}

func AddedComments(path, src string, added []gitio.LineRange, extra []string) []CommentHit {
	lang := LangOf(path)
	if lang == LangNone || len(added) == 0 {
		return nil
	}
	var hits []CommentHit
	for _, c := range Comments(lang, src) {
		if IsDirective(c, extra) {
			continue
		}
		for _, r := range added {
			if r.From <= c.EndLine && c.Line <= r.To {
				line := max(c.Line, r.From)
				hits = append(hits, CommentHit{Path: path, Line: line, Text: firstLine(trimMarkers(c))})
				break
			}
		}
	}
	return hits
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	if len(s) > 120 {
		s = s[:120] + "..."
	}
	return s
}
