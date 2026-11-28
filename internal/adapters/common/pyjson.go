package common

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf16"
)

// IndentASCII is json.dumps(v, indent=2) of Python without the trailing newline: two-space
// indent, no HTML escaping, and every character outside printable ASCII (DEL included)
// written as \uXXXX, an astral one as a surrogate pair. Map keys come sorted and struct
// fields in declaration order, so a caller picks sort_keys by choosing a map or a struct.
func IndentASCII(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	text := strings.TrimSuffix(buf.String(), "\n")
	var out strings.Builder
	for _, r := range text {
		switch {
		case r >= 0x7f && r < 0x10000:
			fmt.Fprintf(&out, `\u%04x`, r)
		case r >= 0x10000:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&out, `\u%04x\u%04x`, hi, lo)
		default:
			out.WriteRune(r)
		}
	}
	return []byte(out.String()), nil
}
