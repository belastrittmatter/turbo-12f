package contextcreator

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const MaxReadBytes = 16 << 10

const TranscriptPath = "transcript.md"

type readable struct {
	Path string
	Text string
	Note string
}

func (r readable) size() int { return len(r.Text) }

func (r readable) heading() string {
	first := ""
	for line := range strings.SplitSeq(r.Text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			return strings.TrimSpace(strings.TrimLeft(line, "#"))
		}
		if first == "" {
			first = line
		}
	}
	if len(first) > 60 {
		first = strings.ToValidUTF8(first[:60], "") + "..."
	}
	return first
}

func indexText(files []readable, firstRun bool) string {
	var b strings.Builder
	for _, f := range files {
		switch {
		case f.Note != "":
			fmt.Fprintf(&b, "- %s (%s)\n", f.Path, f.Note)
		case f.Path == TranscriptPath:
			fmt.Fprintf(&b, "- %s (%d bytes): the whole conversation, every turn\n", f.Path, f.size())
		default:
			fmt.Fprintf(&b, "- %s (%d bytes): %s\n", f.Path, f.size(), f.heading())
		}
	}
	if firstRun {
		b.WriteString("- project.md: none (this is a first run: there is no project frame yet)\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func (e *Engine) readables(st *State, fr frame, turns []Turn) ([]readable, error) {
	var out []readable
	for _, in := range st.Inputs {
		path := "attachments/" + in.Name
		if in.Binary {
			out = append(out, readable{Path: path, Note: fmt.Sprintf("binary, %d bytes: its content is not available", in.Bytes)})
			continue
		}
		b, ok, err := e.store.File(st.ID, "inputs/"+in.Stored)
		if err == nil && !ok {
			err = errors.New("the stored input is missing")
		}
		if err != nil {
			return nil, fmt.Errorf("conversation %s: input %s: %v", st.ID, in.Name, err)
		}
		out = append(out, readable{Path: path, Text: string(b)})
	}
	if fr.Has {
		out = append(out, readable{Path: "project.md", Text: fr.Project})
	}
	for _, s := range fr.Specs {
		out = append(out, readable{Path: "living-specs/" + s.Capability + "/spec.md", Text: s.Text})
	}
	return append(out, readable{Path: TranscriptPath, Text: renderTranscript(turns, 1)}), nil
}

func readFile(files []readable, args map[string]any) (string, error) {
	if err := ReadFileTool.Check(args); err != nil {
		return "", err
	}
	path, _ := args["path"].(string)
	var f *readable
	var names []string
	for i := range files {
		names = append(names, files[i].Path)
		if files[i].Path == path {
			f = &files[i]
		}
	}
	if f == nil {
		return "", fmt.Errorf("%q is not a file you can read: the files are %s", path, strings.Join(names, ", "))
	}
	if f.Note != "" {
		return "", fmt.Errorf("%s cannot be read: %s", path, f.Note)
	}
	offset, limit := 0, MaxReadBytes
	if n, ok := toInt(args["offset"]); ok {
		offset = n
	}
	if n, ok := toInt(args["limit"]); ok {
		limit = min(n, MaxReadBytes)
	}
	size := len(f.Text)
	if offset > size || (offset == size && size > 0) {
		return "", fmt.Errorf("offset %d is past the end of %s, which has %d bytes", offset, path, size)
	}
	start := offset
	for start < size && !utf8.RuneStart(f.Text[start]) {
		start++
	}
	end := min(size, start+limit)
	for end > start && end < size && !utf8.RuneStart(f.Text[end]) {
		end--
	}
	if end == start && start < size {
		_, w := utf8.DecodeRuneInString(f.Text[start:])
		end = start + w
	}
	text := f.Text[start:end]
	out := fmt.Sprintf("=== %s (bytes %d-%d of %d) ===\n%s", path, start, end, size, text)
	if end < size {
		out += fmt.Sprintf("\n(more: call read_file again with path %q and offset %d)", path, end)
	}
	return out, nil
}

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), n == float64(int(n))
	case json.Number:
		i, err := n.Int64()
		return int(i), err == nil
	}
	return 0, false
}
