// Package skillfix builds the tarballs and profiles the skills tests share: the layout of a
// GitHub codeload archive with a skill in it, and the members an attacker would add.
package skillfix

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

const (
	Rev      = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	OtherRev = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	Top      = "owner-name-" + Rev
	SkillMD  = "---\nname: vitest\ndescription: Vitest helpers\n---\n\n# Vitest\nbody\n"
	// CommandMD is a command file with a frontmatter description and a heading.
	CommandMD = "---\nallowed-tools: Bash(git:*)\ndescription: old words\n---\n\n" +
		"You are a reviewer.\n\n# Security Review\n\nLook for bugs.\n"
)

// File is one regular file of the repo.
type File struct{ Name, Data string }

// Files is the repo every test starts from.
func Files() []File {
	return []File{
		{"skills/vitest/SKILL.md", SkillMD},
		{"skills/vitest/references/api.md", "api\n"},
		{"skills/vitest/references/deep/mock.md", "mock\n"},
		{"skills/vitest/scripts/run.sh", "echo never run\n"},
		{"skills/vitest/agents/helper.md", "agent\n"},
		{"skills/other/SKILL.md", "---\nname: other\ndescription: x\n---\n"},
		{"README.md", "readme\n"},
		{".claude/commands/security-review.md", CommandMD},
	}
}

// Without is files minus the ones whose name starts with prefix.
func Without(files []File, prefix string) []File {
	var out []File
	for _, f := range files {
		if len(f.Name) < len(prefix) || f.Name[:len(prefix)] != prefix {
			out = append(out, f)
		}
	}
	return out
}

// Reversed is files in the opposite order.
func Reversed(files []File) []File {
	out := make([]File, len(files))
	for i, f := range files {
		out[len(files)-1-i] = f
	}
	return out
}

// Entry is a raw tar member for the cases a regular file cannot express.
type Entry struct {
	Name string
	Type byte
	Link string
	Data string
}

// Reg is a regular member with an arbitrary name.
func Reg(name, data string) Entry { return Entry{Name: name, Type: tar.TypeReg, Data: data} }

// Special is a member of the given type (a link, device or FIFO) with no data.
func Special(name string, typeflag byte, link string) Entry {
	return Entry{Name: name, Type: typeflag, Link: link}
}

// Archive is a tar.gz as codeload writes it: a pax global header, the top directory
// `prefix`, then files in the order given (each with a different modification time), then
// the extra members.
func Archive(prefix string, files []File, extra ...Entry) []byte {
	var raw bytes.Buffer
	tw := tar.NewWriter(&raw)
	must(tw.WriteHeader(&tar.Header{Name: "pax_global_header", Typeflag: tar.TypeXGlobalHeader,
		PAXRecords: map[string]string{"comment": Rev}}))
	must(tw.WriteHeader(&tar.Header{Name: prefix + "/", Typeflag: tar.TypeDir, Mode: 0o755}))
	for i, f := range files {
		must(tw.WriteHeader(&tar.Header{Name: prefix + "/" + f.Name, Typeflag: tar.TypeReg, Mode: 0o644,
			Size: int64(len(f.Data)), ModTime: time.Unix(int64(1000+i*37), 0)}))
		_, err := tw.Write([]byte(f.Data))
		must(err)
	}
	for _, e := range extra {
		h := &tar.Header{Name: e.Name, Typeflag: e.Type, Linkname: e.Link, Mode: 0o644}
		if e.Type == tar.TypeReg {
			h.Size = int64(len(e.Data))
		}
		must(tw.WriteHeader(h))
		if e.Type == tar.TypeReg {
			_, err := tw.Write([]byte(e.Data))
			must(err)
		}
	}
	must(tw.Close())
	return Gzip(raw.Bytes())
}

// Standard is the repo's archive under its usual top directory.
func Standard(extra ...Entry) []byte { return Archive(Top, Files(), extra...) }

// Gzip compresses data.
func Gzip(data []byte) []byte {
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	_, err := zw.Write(data)
	must(err)
	must(zw.Close())
	return out.Bytes()
}

func must(err error) {
	if err != nil {
		panic(fmt.Sprintf("skillfix: %v", err))
	}
}

// Pin is the usual pin of the vitest skill with the given keys replaced; a nil value drops
// the key. The result is JSON text.
func Pin(change map[string]any) string {
	pin := map[string]any{"repo": "owner/name", "rev": Rev, "path": "skills/vitest",
		"include": []string{"SKILL.md", "references/**"}, "roles": []string{"red"}}
	for k, v := range change {
		if v == nil {
			delete(pin, k)
		} else {
			pin[k] = v
		}
	}
	return mustJSON(pin)
}

// WrapPin is the pin of a wrapped command file.
func WrapPin(path string) string {
	return mustJSON(map[string]any{"repo": "owner/name", "rev": Rev, "path": path, "wrap": true,
		"roles": []string{"reviewer-bugs"}})
}

// Profile is a profile file with the given skills (name to pin JSON), in the order given.
func Profile(names []string, pins map[string]string) string {
	var out strings.Builder
	out.WriteString(`{"version": 1, "name": "p", "skills": {`)
	for i, n := range names {
		if i > 0 {
			out.WriteString(", ")
		}
		out.WriteString(mustJSON(n) + ": " + pins[n])
	}
	return out.String() + "}}"
}

// Vitest is a profile with one pin, the usual vitest one.
func Vitest(pin string) string { return Profile([]string{"vitest"}, map[string]string{"vitest": pin}) }

func mustJSON(v any) string {
	data, err := json.Marshal(v)
	must(err)
	return string(data)
}
