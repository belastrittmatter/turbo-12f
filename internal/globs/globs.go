// Package globs matches repo-relative POSIX paths against the globs a
// profile names. `**/` matches any directory prefix, including none, so
// `**/*.test.ts` also matches `a.test.ts`; `dir/**` matches everything under
// `dir`; `*` also crosses `/`, so a glob errs on the side of matching more.
package globs

import (
	"regexp"
	"strings"
)

// Regex compiles one glob into a regular expression that must match the whole path.
func Regex(glob string) (*regexp.Regexp, error) {
	var out strings.Builder
	out.WriteString(`^(?s:`)
	for i := 0; i < len(glob); {
		switch {
		case strings.HasPrefix(glob[i:], "**/"):
			out.WriteString(`(?:.*/)?`)
			i += 3
		case strings.HasPrefix(glob[i:], "**"):
			out.WriteString(`.*`)
			i += 2
		case glob[i] == '*':
			out.WriteString(`.*`)
			i++
		case glob[i] == '?':
			out.WriteString(`.`)
			i++
		case glob[i] == '[' && closing(glob, i+2) != -1:
			end := closing(glob, i+2)
			body := glob[i+1 : end]
			if body[0] == '!' {
				body = "^" + body[1:]
			}
			// A `[` inside the set is a plain character (Python's fnmatch reading); RE2 would
			// read `[:alpha:]` there as a POSIX class.
			body = strings.ReplaceAll(strings.ReplaceAll(body, `\`, `\\`), "[", `\[`)
			out.WriteString("[" + body + "]")
			i = end + 1
		default:
			out.WriteString(regexp.QuoteMeta(glob[i : i+1]))
			i++
		}
	}
	out.WriteString(`)$`)
	return regexp.Compile(out.String())
}

func closing(glob string, from int) int {
	if from > len(glob) {
		return -1
	}
	at := strings.IndexByte(glob[from:], ']')
	if at == -1 {
		return -1
	}
	return from + at
}

// Match reports whether path matches any of globs. A glob that does not compile matches nothing;
// prepare refuses such globs by compiling them first.
func Match(path string, globs []string) bool {
	for _, g := range globs {
		if re, err := Regex(g); err == nil && re.MatchString(path) {
			return true
		}
	}
	return false
}
