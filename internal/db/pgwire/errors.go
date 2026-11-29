package pgwire

import "strings"

// Error is an ErrorResponse from the server. Every field is the server's text, empty when the server sent none.
type Error struct {
	Severity         string
	Code             string // SQLSTATE
	Message          string
	Detail           string
	Hint             string
	Position         string
	InternalPosition string
	InternalQuery    string
	Where            string
	Schema           string
	Table            string
	Column           string
	DataType         string
	Constraint       string
	File             string
	Line             string
	Routine          string
}

func (e *Error) Error() string {
	var b strings.Builder
	if e.Severity != "" {
		b.WriteString(e.Severity)
		b.WriteString(": ")
	}
	b.WriteString(e.Message)
	if e.Code != "" {
		b.WriteString(" (SQLSTATE ")
		b.WriteString(e.Code)
		b.WriteByte(')')
	}
	return b.String()
}

// parseError decodes the fields of an ErrorResponse (or NoticeResponse) body.
func parseError(body []byte) *Error {
	e := &Error{}
	for len(body) > 0 && body[0] != 0 {
		code := body[0]
		body = body[1:]
		end := indexNul(body)
		val := string(body[:end])
		if end < len(body) {
			end++
		}
		body = body[end:]
		switch code {
		case 'S':
			if e.Severity == "" {
				e.Severity = val
			}
		case 'V': // never localized, preferred over S
			e.Severity = val
		case 'C':
			e.Code = val
		case 'M':
			e.Message = val
		case 'D':
			e.Detail = val
		case 'H':
			e.Hint = val
		case 'P':
			e.Position = val
		case 'p':
			e.InternalPosition = val
		case 'q':
			e.InternalQuery = val
		case 'W':
			e.Where = val
		case 's':
			e.Schema = val
		case 't':
			e.Table = val
		case 'c':
			e.Column = val
		case 'd':
			e.DataType = val
		case 'n':
			e.Constraint = val
		case 'F':
			e.File = val
		case 'L':
			e.Line = val
		case 'R':
			e.Routine = val
		}
	}
	return e
}

func indexNul(b []byte) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return len(b)
}
