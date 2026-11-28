package product

import (
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func CommandCoverage(argv []string) record.CheckCoverage {
	if len(argv) == 0 {
		return record.CoverageSkipped
	}
	if IsNoopCommand(argv) {
		return record.CoverageNoopTrue
	}
	return record.CoverageRan
}

func IsNoopCommand(argv []string) bool {
	args, ok := unwrapEnv(argv)
	if !ok || len(args) == 0 {
		return false
	}
	if len(args) == 1 && isNoopExecutable(args[0]) {
		return true
	}
	if script, ok := shellDashCScript(args); ok {
		return isNoopShellScript(script)
	}
	return false
}

func unwrapEnv(argv []string) ([]string, bool) {
	args := argv
	for len(args) > 0 && filepath.Base(args[0]) == "env" {
		i := 1
	envArgs:
		for i < len(args) {
			a := args[i]
			switch {
			case a == "--":
				i++
				break envArgs
			case a == "-i", a == "--ignore-environment", a == "-0", a == "--null":
				i++
			case a == "-u", a == "--unset", a == "-C", a == "--chdir":
				if i+1 >= len(args) {
					return nil, false
				}
				i += 2
			case strings.HasPrefix(a, "--unset="), strings.HasPrefix(a, "--chdir="):
				i++
			case strings.HasPrefix(a, "-"):
				return nil, false
			case strings.Contains(a, "="):
				i++
			default:
				break envArgs
			}
		}
		args = args[i:]
	}
	return args, len(args) > 0
}

func isNoopExecutable(cmd string) bool {
	return cmd == "true" || cmd == "/bin/true" || cmd == "/usr/bin/true" || cmd == ":"
}

func shellDashCScript(args []string) (string, bool) {
	switch filepath.Base(args[0]) {
	case "sh", "bash", "dash", "zsh":
	default:
		return "", false
	}
	sawC := false
	i := 1
	for i < len(args) {
		a := args[i]
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			break
		}
		if strings.HasPrefix(a, "--") {
			switch a {
			case "--login", "--norc", "--noprofile":
				i++
				continue
			default:
				return "", false
			}
		}
		if a == "-o" {
			if i+1 >= len(args) {
				return "", false
			}
			i += 2
			continue
		}
		for _, ch := range a[1:] {
			switch ch {
			case 'c':
				sawC = true
			case 'l', 'e', 'x', 'v', 'u', 'f', 'n', 'a', 'b', 'h', 'm', 'C', 'i', 's':
			default:
				return "", false
			}
		}
		i++
	}
	if !sawC || i >= len(args) {
		return "", false
	}
	return args[i], true
}

func isNoopShellScript(script string) bool {
	var words []string
	var cur strings.Builder
	inWord := false
	pendingOp := false
	var quote byte
	escaped := false

	flushWord := func() {
		if inWord {
			words = append(words, cur.String())
			cur.Reset()
			inWord = false
		}
	}
	flushStmt := func(requireNonEmpty bool) bool {
		flushWord()
		if requireNonEmpty && len(words) == 0 {
			return false
		}
		if !isNoopStatement(words) {
			return false
		}
		words = nil
		pendingOp = false
		return true
	}

	for i := 0; i < len(script); i++ {
		ch := script[i]
		switch {
		case escaped:
			if ch != '\n' {
				cur.WriteByte(ch)
				inWord = true
			}
			escaped = false
		case quote == '\'':
			if ch == '\'' {
				quote = 0
			} else {
				cur.WriteByte(ch)
			}
		case quote == '"':
			switch ch {
			case '"':
				quote = 0
			case '\\':
				if i+1 >= len(script) {
					return false
				}
				next := script[i+1]
				switch next {
				case '$', '`', '"', '\\':
					cur.WriteByte(next)
					i++
				case '\n':
					i++
				default:
					cur.WriteByte(ch)
				}
			case '$', '`':
				return false
			default:
				cur.WriteByte(ch)
			}
		default:
			switch ch {
			case ' ', '\t', '\r':
				flushWord()
			case '\n', ';':
				if !flushStmt(pendingOp) {
					return false
				}
			case '#':
				if !inWord {
					for i+1 < len(script) && script[i+1] != '\n' {
						i++
					}
				} else {
					cur.WriteByte(ch)
				}
			case '&':
				if i+1 < len(script) && script[i+1] == '&' {
					if !flushStmt(true) {
						return false
					}
					pendingOp = true
					i++
				} else {
					return false
				}
			case '|':
				if i+1 < len(script) && script[i+1] == '|' {
					if !flushStmt(true) {
						return false
					}
					pendingOp = true
					i++
				} else {
					return false
				}
			case '\'', '"':
				quote = ch
				inWord = true
			case '\\':
				escaped = true
				inWord = true
			case '$', '`', '>', '<', '(', ')', '{', '}', '*', '?', '[', ']', '!':
				return false
			default:
				cur.WriteByte(ch)
				inWord = true
			}
		}
	}
	if quote != 0 || escaped {
		return false
	}
	return flushStmt(pendingOp)
}

func isNoopStatement(words []string) bool {
	switch len(words) {
	case 0:
		return true
	case 1:
		return isNoopExecutable(words[0])
	case 2:
		return words[0] == "exit" && words[1] == "0"
	default:
		return false
	}
}
