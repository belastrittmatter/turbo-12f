// Package inputs turns the files a person hands the Context creator into plain text. Text formats are read
// as they are, pdf goes through pdftotext, docx through pandoc, and xlsx through a small reader of the
// workbook's zip and XML; any other type is refused. Nothing here reaches the network.
package inputs

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// textTypes are read as text.
var textTypes = []string{".md", ".markdown", ".txt", ".json", ".csv", ".yaml", ".yml"}

// Supported lists the accepted file types for a message.
func Supported() string {
	return strings.Join(append(append([]string{}, textTypes...), ".pdf", ".docx", ".xlsx"), ", ")
}

// Options are the external programs; the zero value uses the real ones.
type Options struct {
	// LookPath finds a program; nil is exec.LookPath.
	LookPath func(string) (string, error)
	// Run runs a program and returns its stdout; nil runs it for real.
	Run func(name string, args ...string) ([]byte, error)
}

func (o Options) lookPath(name string) (string, error) {
	if o.LookPath != nil {
		return o.LookPath(name)
	}
	return exec.LookPath(name)
}

func (o Options) run(name string, args ...string) ([]byte, error) {
	if o.Run != nil {
		return o.Run(name, args...)
	}
	var stderr bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%v: %s", err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Convert reads the file at p and returns its text. The error says why a file was refused: an unsupported
// type, a converter that is not installed, a file that is not text or not valid for its type.
func (o Options) Convert(p string) (string, error) {
	name := filepath.Base(p)
	// An absolute path never starts with "-": a converter cannot read the file name as an option.
	p, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("input %s: %v", name, err)
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch {
	case contains(textTypes, ext):
		data, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("input %s: %v", name, err)
		}
		if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
			return "", fmt.Errorf("input %s: not valid UTF-8 text", name)
		}
		return string(data), nil
	case ext == ".pdf":
		return o.external(p, "pdftotext", "poppler-utils", "-layout", "-enc", "UTF-8", p, "-")
	case ext == ".docx":
		return o.external(p, "pandoc", "pandoc", "-f", "docx", "-t", "plain", "--wrap=none", p)
	case ext == ".xlsx":
		data, err := os.ReadFile(p)
		if err != nil {
			return "", fmt.Errorf("input %s: %v", name, err)
		}
		text, err := XLSX(data)
		if err != nil {
			return "", fmt.Errorf("input %s: %v", name, err)
		}
		return text, nil
	}
	shown := ext
	if shown == "" {
		shown = "(no extension)"
	}
	return "", fmt.Errorf("input %s: the type %s is not supported; supported types: %s", name, shown, Supported())
}

func (o Options) external(p, program, pkg string, args ...string) (string, error) {
	name := filepath.Base(p)
	if _, err := o.lookPath(program); err != nil {
		return "", fmt.Errorf("input %s: converting %s needs %s (package %s), which is not on PATH; install it or convert the file to text", name, strings.ToLower(filepath.Ext(name)), program, pkg)
	}
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("input %s: %v", name, err)
	}
	out, err := o.run(program, args...)
	if err != nil {
		return "", fmt.Errorf("input %s: %s failed: %v", name, program, err)
	}
	return string(out), nil
}

func contains(list []string, s string) bool {
	return slices.Contains(list, s)
}

// XLSX is the text of a workbook: one `## Sheet: <name>` per sheet, then one line per row with the cells'
// text separated by tabs. Shared strings, inline strings, numbers and booleans are read; formulas show their
// last stored value; nothing is calculated.
func XLSX(data []byte) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("not a valid xlsx workbook: %v", err)
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	read := func(name string) ([]byte, error) {
		f, ok := files[name]
		if !ok {
			return nil, fmt.Errorf("missing %s", name)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer rc.Close()
		return io.ReadAll(io.LimitReader(rc, 64<<20))
	}
	var shared []string
	if raw, err := read("xl/sharedStrings.xml"); err == nil {
		if shared, err = sharedStrings(raw); err != nil {
			return "", fmt.Errorf("xl/sharedStrings.xml: %v", err)
		}
	}
	sheets, err := sheetList(read)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, sh := range sheets {
		raw, err := read(sh.path)
		if err != nil {
			return "", err
		}
		rows, err := sheetRows(raw, shared)
		if err != nil {
			return "", fmt.Errorf("%s: %v", sh.path, err)
		}
		fmt.Fprintf(&b, "## Sheet: %s\n", sh.name)
		for _, row := range rows {
			b.WriteString(strings.TrimRight(strings.Join(row, "\t"), "\t") + "\n")
		}
		b.WriteString("\n")
	}
	return strings.TrimRight(b.String(), "\n") + "\n", nil
}

type sheetRef struct{ name, path string }

func sheetList(read func(string) ([]byte, error)) ([]sheetRef, error) {
	wb, err := read("xl/workbook.xml")
	if err != nil {
		return nil, fmt.Errorf("not a valid xlsx workbook: %v", err)
	}
	var book struct {
		Sheets []struct {
			Name string `xml:"name,attr"`
			ID   string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
		} `xml:"sheets>sheet"`
	}
	if err := xml.Unmarshal(wb, &book); err != nil {
		return nil, fmt.Errorf("xl/workbook.xml: %v", err)
	}
	targets := map[string]string{}
	if rels, err := read("xl/_rels/workbook.xml.rels"); err == nil {
		var doc struct {
			Rels []struct {
				ID     string `xml:"Id,attr"`
				Target string `xml:"Target,attr"`
			} `xml:"Relationship"`
		}
		if err := xml.Unmarshal(rels, &doc); err != nil {
			return nil, fmt.Errorf("xl/_rels/workbook.xml.rels: %v", err)
		}
		for _, r := range doc.Rels {
			targets[r.ID] = r.Target
		}
	}
	var out []sheetRef
	for i, s := range book.Sheets {
		p := fmt.Sprintf("xl/worksheets/sheet%d.xml", i+1)
		if t, ok := targets[s.ID]; ok {
			if after, ok0 := strings.CutPrefix(t, "/"); ok0 {
				p = after
			} else {
				p = path.Join("xl", t)
			}
		}
		out = append(out, sheetRef{name: s.Name, path: p})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the workbook has no sheet")
	}
	return out, nil
}

// text is the character data of a shared or inline string: the text of every <t> in it, so rich text runs join.
type text struct {
	Parts []string `xml:"t"`
	Runs  []struct {
		Text string `xml:"t"`
	} `xml:"r"`
}

func (t text) String() string {
	var b strings.Builder
	for _, p := range t.Parts {
		b.WriteString(p)
	}
	for _, r := range t.Runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

func sharedStrings(raw []byte) ([]string, error) {
	var doc struct {
		Items []text `xml:"si"`
	}
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	out := make([]string, len(doc.Items))
	for i, it := range doc.Items {
		out[i] = it.String()
	}
	return out, nil
}

type cell struct {
	Ref    string `xml:"r,attr"`
	Type   string `xml:"t,attr"`
	Value  string `xml:"v"`
	Inline *text  `xml:"is"`
}

func sheetRows(raw []byte, shared []string) ([][]string, error) {
	var doc struct {
		Rows []struct {
			Cells []cell `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	var rows [][]string
	for _, r := range doc.Rows {
		var row []string
		for _, c := range r.Cells {
			col := columnIndex(c.Ref)
			if col >= maxColumns {
				return nil, fmt.Errorf("cell %s is past the last column of a sheet (XFD)", c.Ref)
			}
			for col >= 0 && len(row) < col {
				row = append(row, "")
			}
			value, err := cellText(c, shared)
			if err != nil {
				return nil, err
			}
			row = append(row, strings.NewReplacer("\t", " ", "\n", " ", "\r", "").Replace(value))
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func cellText(c cell, shared []string) (string, error) {
	switch c.Type {
	case "s":
		i, err := strconv.Atoi(strings.TrimSpace(c.Value))
		if err != nil || i < 0 || i >= len(shared) {
			return "", fmt.Errorf("cell %s names shared string %q, which does not exist", c.Ref, c.Value)
		}
		return shared[i], nil
	case "inlineStr":
		if c.Inline != nil {
			return c.Inline.String(), nil
		}
		return "", nil
	case "b":
		if strings.TrimSpace(c.Value) == "1" {
			return "TRUE", nil
		}
		return "FALSE", nil
	}
	return c.Value, nil
}

// maxColumns is the number of columns of a sheet, XFD being the last.
const maxColumns = 16384

// columnIndex is the zero-based column of a reference such as "C7" (A is 0), or -1 when it has none. A
// reference past the last column gives maxColumns or more.
func columnIndex(ref string) int {
	n := 0
	seen := false
	for _, r := range ref {
		if r < 'A' || r > 'Z' {
			break
		}
		n = min(n*26+int(r-'A')+1, maxColumns+1)
		seen = true
	}
	if !seen {
		return -1
	}
	return n - 1
}

// Names makes a unique file name for each input, in order: the base name, then `-2`, `-3` before the extension
// when two inputs share one.
func Names(paths []string) []string {
	used := map[string]bool{}
	out := make([]string, len(paths))
	for i, p := range paths {
		base := filepath.Base(p)
		name := base
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		for n := 2; used[name]; n++ {
			name = stem + "-" + strconv.Itoa(n) + ext
		}
		used[name] = true
		out[i] = name
	}
	return out
}
