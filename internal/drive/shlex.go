package drive

import (
	"fmt"
	"strings"
)

// Split reads a command line the way Python's shlex.split does (POSIX mode): words are cut at
// blanks, single quotes keep everything, double quotes keep everything but let a backslash escape
// `"`, `\`, `$` and a backtick, and a backslash outside quotes escapes the next character. An
// unbalanced quote or a trailing backslash is an error.
func Split(line string) ([]string, error) {
	var words []string
	var word strings.Builder
	inWord := false
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		switch c := rs[i]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			if inWord {
				words, word, inWord = append(words, word.String()), strings.Builder{}, false
			}
		case c == '\'':
			inWord = true
			end := i + 1
			for end < len(rs) && rs[end] != '\'' {
				end++
			}
			if end == len(rs) {
				return nil, fmt.Errorf("No closing quotation")
			}
			word.WriteString(string(rs[i+1 : end]))
			i = end
		case c == '"':
			inWord = true
			i++
			for ; i < len(rs) && rs[i] != '"'; i++ {
				if rs[i] == '\\' && i+1 < len(rs) && strings.ContainsRune("\"\\$`", rs[i+1]) {
					i++
				}
				word.WriteRune(rs[i])
			}
			if i == len(rs) {
				return nil, fmt.Errorf("No closing quotation")
			}
		case c == '\\':
			if i+1 == len(rs) {
				return nil, fmt.Errorf("No escaped character")
			}
			inWord = true
			i++
			word.WriteRune(rs[i])
		default:
			inWord = true
			word.WriteRune(c)
		}
	}
	if inWord {
		words = append(words, word.String())
	}
	return words, nil
}

// Quote is shlex.quote: the word as one shell word.
func Quote(s string) string {
	if s == "" {
		return "''"
	}
	safe := true
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("_@%+=:,./-", c)) {
			safe = false
			break
		}
	}
	if safe {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'"'"'`) + "'"
}

// Join is shlex.join: each word quoted, joined by one space.
func Join(words []string) string {
	quoted := make([]string, len(words))
	for i, w := range words {
		quoted[i] = Quote(w)
	}
	return strings.Join(quoted, " ")
}
