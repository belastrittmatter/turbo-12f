package agyrpc

import (
	"io"
	"os"
	"regexp"
	"strings"
)

// logTailBytes is how much of agy's log is searched for the model API error: the last attempts are at the end.
const logTailBytes = 256 << 10

// modelErrorRe matches agy's own record of a failed model request, e.g.
// "Run: attempt 2 failed (Error 429, Message: You exceeded your current quota, ..., Status: RESOURCE_EXHAUSTED".
var modelErrorRe = regexp.MustCompile(`(?m)Error (\d{3}), Message: (.{1,300}?)(?:, Status: ([A-Z_]+)|$)`)

// LastModelError is the latest failed model request agy logged to path, as "HTTP 429 RESOURCE_EXHAUSTED: You exceeded
// your current quota ..." ("" when the log has none or cannot be read). agy retries such a request for minutes
// without printing anything, so this log is the only place the reason is.
func LastModelError(path string) string {
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > logTailBytes {
		if _, err := f.Seek(-logTailBytes, io.SeekEnd); err != nil {
			return ""
		}
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	all := modelErrorRe.FindAllStringSubmatch(string(data), -1)
	if len(all) == 0 {
		return ""
	}
	m := all[len(all)-1]
	out := "HTTP " + m[1]
	if m[3] != "" {
		out += " " + m[3]
	}
	return out + ": " + strings.TrimSpace(m[2])
}
