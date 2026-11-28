package wizard

import (
	"errors"
	"strings"
)

// quote is Python's shlex.quote: the word as one POSIX shell word.
func quote(s string) string {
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

// join is Python's shlex.join: a command line that a POSIX shell reads back as argv.
func join(argv []string) string {
	words := make([]string, len(argv))
	for i, a := range argv {
		words[i] = quote(a)
	}
	return strings.Join(words, " ")
}

// split is Python's shlex.split: a POSIX shell's words, without expansion or comments.
func split(s string) ([]string, error) {
	var words []string
	var word strings.Builder
	inWord := false
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		case c == '\\':
			i++
			if i == len(runes) {
				return nil, errors.New("no escaped character")
			}
			word.WriteRune(runes[i])
			inWord = true
		case c == '\'':
			end := indexRune(runes, i+1, '\'')
			if end < 0 {
				return nil, errors.New("no closing quotation")
			}
			word.WriteString(string(runes[i+1 : end]))
			i, inWord = end, true
		case c == '"':
			inWord = true
			closed := false
			for i++; i < len(runes); i++ {
				d := runes[i]
				if d == '"' {
					closed = true
					break
				}
				if d == '\\' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\\') {
					i++
					d = runes[i]
				}
				word.WriteRune(d)
			}
			if !closed {
				return nil, errors.New("no closing quotation")
			}
		default:
			word.WriteRune(c)
			inWord = true
		}
	}
	if inWord {
		words = append(words, word.String())
	}
	return words, nil
}

func indexRune(runes []rune, from int, r rune) int {
	for i := from; i < len(runes); i++ {
		if runes[i] == r {
			return i
		}
	}
	return -1
}
