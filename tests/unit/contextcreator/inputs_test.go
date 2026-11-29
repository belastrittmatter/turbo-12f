package contextcreator_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
	"github.com/huyle-gradion/turbo-12f/internal/contextcreator/inputs"
)

func TestTextFilesAreReadAsTheyAre(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, text := range map[string]string{"a.md": "# A\n", "b.TXT": "plain\n", "c.json": `{"a": 1}`, "d.csv": "x,y\n1,2\n", "e.yaml": "a: 1\n", "f.yml": "b: 2\n"} {
		write(t, dir, name, text)
		got, err := inputs.Options{}.Convert(filepath.Join(dir, name))
		if err != nil || got != text {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

func TestAFileOfAnyOtherTypeIsRefusedWithAClearMessage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "shot.png", "\x89PNG")
	write(t, dir, "README", "text")
	write(t, dir, "bad.md", "\xff\xfe not utf8 \x00")
	for name, want := range map[string]string{
		"shot.png": "input shot.png: the type .png is not supported; supported types: .md,",
		"README":   "input README: the type (no extension) is not supported",
		"bad.md":   "input bad.md: not valid UTF-8 text",
		"gone.md":  "input gone.md:",
	} {
		_, err := inputs.Options{}.Convert(filepath.Join(dir, name))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
}

func TestAMissingConverterIsAClearErrorNotACrash(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, dir, "a.pdf", "%PDF")
	write(t, dir, "a.docx", "PK")
	missing := inputs.Options{LookPath: func(string) (string, error) { return "", errors.New("not found") }}
	for name, want := range map[string][]string{
		"a.pdf":  {"input a.pdf: converting .pdf needs pdftotext (package poppler-utils), which is not on PATH"},
		"a.docx": {"input a.docx: converting .docx needs pandoc (package pandoc), which is not on PATH"},
	} {
		_, err := missing.Convert(filepath.Join(dir, name))
		if err == nil || !strings.Contains(err.Error(), want[0]) {
			t.Errorf("%s: %v", name, err)
		}
	}
	var asked []string
	fake := inputs.Options{LookPath: func(s string) (string, error) { return "/bin/" + s, nil },
		Run: func(name string, args ...string) ([]byte, error) {
			asked = append(asked, name+" "+strings.Join(args, " "))
			return []byte("converted\n"), nil
		}}
	for _, name := range []string{"a.pdf", "a.docx"} {
		if got, err := fake.Convert(filepath.Join(dir, name)); err != nil || got != "converted\n" {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
	if !strings.HasPrefix(asked[0], "pdftotext -layout") || !strings.HasPrefix(asked[1], "pandoc -f docx -t plain") {
		t.Errorf("converters were run as %q", asked)
	}
	failing := inputs.Options{LookPath: fake.LookPath, Run: func(string, ...string) ([]byte, error) { return nil, errors.New("exit status 1: bad file") }}
	if _, err := failing.Convert(filepath.Join(dir, "a.pdf")); err == nil || !strings.Contains(err.Error(), "pdftotext failed: exit status 1: bad file") {
		t.Errorf("a converter that fails: %v", err)
	}
}

func TestAPdfAndADocxAreConvertedWhenTheConvertersAreInstalled(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Log("pdftotext is not installed: the pdf case is skipped")
	} else {
		write(t, dir, "a.pdf", "%PDF-1.1\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n"+
			"3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 200 100]/Contents 4 0 R/Resources<</Font<</F1 5 0 R>>>>>>endobj\n"+
			"4 0 obj<</Length 39>>\nstream\nBT /F1 12 Tf 10 50 Td (Hello PDF) Tj ET\nendstream\nendobj\n"+
			"5 0 obj<</Type/Font/Subtype/Type1/BaseFont/Helvetica>>endobj\ntrailer<</Root 1 0 R/Size 6>>\n%%EOF\n")
		if got, err := (inputs.Options{}).Convert(filepath.Join(dir, "a.pdf")); err != nil || !strings.Contains(got, "Hello PDF") {
			t.Errorf("pdf: %q %v", got, err)
		}
	}
	if _, err := exec.LookPath("pandoc"); err != nil {
		t.Log("pandoc is not installed: the docx case is skipped")
		return
	}
	docx := zipOf(t, map[string]string{
		"[Content_Types].xml": `<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/></Types>`,
		"_rels/.rels":         `<?xml version="1.0"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/document.xml":   `<?xml version="1.0"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>Hello DOCX</w:t></w:r></w:p></w:body></w:document>`,
	})
	if err := os.WriteFile(filepath.Join(dir, "a.docx"), docx, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := (inputs.Options{}).Convert(filepath.Join(dir, "a.docx")); err != nil || !strings.Contains(got, "Hello DOCX") {
		t.Errorf("docx: %q %v", got, err)
	}
}

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, text := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestAnXlsxIsReadAsSheetsOfTabSeparatedRows(t *testing.T) {
	t.Parallel()
	const ns = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	book := zipOf(t, map[string]string{
		"xl/workbook.xml": `<workbook ` + ns + `><sheets><sheet name="Questions" sheetId="1" r:id="rId1"/><sheet name="Answers" sheetId="2" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="x" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="x" Target="/xl/worksheets/data2.xml"/></Relationships>`,
		"xl/sharedStrings.xml": `<sst ` + ns + `><si><t>Question</t></si><si><r><t>Rich </t></r><r><rPr/><t>text</t></r></si><si><t>Who?</t></si></sst>`,
		"xl/worksheets/sheet1.xml": `<worksheet ` + ns + `><sheetData>` +
			`<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c></row>` +
			`<row r="2"><c r="A2" t="s"><v>2</v></c><c r="C2"><v>42.5</v></c><c r="D2" t="b"><v>1</v></c></row>` +
			`</sheetData></worksheet>`,
		"xl/worksheets/data2.xml": `<worksheet ` + ns + `><sheetData><row r="1"><c r="B1" t="inlineStr"><is><t>inline</t></is></c><c r="C1" t="str"><v>formula text</v></c></row></sheetData></worksheet>`,
	})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "plan.xlsx"), book, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := inputs.Options{}.Convert(filepath.Join(dir, "plan.xlsx"))
	if err != nil {
		t.Fatal(err)
	}
	want := "## Sheet: Questions\nQuestion\tRich text\nWho?\t\t42.5\tTRUE\n\n## Sheet: Answers\n\tinline\tformula text\n"
	if got != want {
		t.Errorf("xlsx text:\n%q\nwant\n%q", got, want)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.xlsx"), []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (inputs.Options{}).Convert(filepath.Join(dir, "bad.xlsx")); err == nil || !strings.Contains(err.Error(), "input bad.xlsx: not a valid xlsx workbook") {
		t.Errorf("a file that is not a workbook: %v", err)
	}
}

func TestStartRefusesAnUnsupportedFileBeforeCreatingAnything(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	write(t, filepath.Dir(g.Repo.Dir), "shot.png", "x")
	_, err := g.engine().Start(contextcreator.StartArgs{Repo: g.Repo.Dir, Project: "chatbridge", Request: "x",
		Files: []string{filepath.Join(filepath.Dir(g.Repo.Dir), "shot.png")}})
	if err == nil || !strings.Contains(err.Error(), "the type .png is not supported") {
		t.Fatalf("start: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(g.Repo.Home, "context")); statErr == nil {
		t.Error("a refused input left a conversation behind")
	}
	if len(g.S.specs) != 0 {
		t.Error("a refused input started a session")
	}
}

func TestInputsWithTheSameNameAreKeptApart(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	root := filepath.Dir(g.Repo.Dir)
	write(t, root, "one/notes.md", "first\n")
	write(t, root, "two/notes.md", "second\n")
	id := g.start(filepath.Join(root, "one/notes.md"), filepath.Join(root, "two/notes.md"))
	st := g.state(id)
	if len(st.Inputs) != 2 || st.Inputs[0].Name != "notes.md" || st.Inputs[1].Name != "notes-2.md" {
		t.Fatalf("inputs %+v", st.Inputs)
	}
	prompt := g.S.of("-turn")[0].Prompt
	if !strings.Contains(prompt, "- attachments/notes.md (6 bytes): first") || !strings.Contains(prompt, "- attachments/notes-2.md (7 bytes): second") {
		t.Errorf("attachments:\n%s", prompt)
	}
}

func TestACellPastTheLastColumnOfASheetIsRefusedInsteadOfPaddingMillionsOfCells(t *testing.T) {
	t.Parallel()
	const ns = `xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"`
	for _, ref := range []string{"AAAAAA1", "XFE1", strings.Repeat("Z", 40) + "1"} {
		book := zipOf(t, map[string]string{
			"xl/workbook.xml":            `<workbook ` + ns + `><sheets><sheet name="S" sheetId="1" r:id="rId1"/></sheets></workbook>`,
			"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="x" Target="worksheets/sheet1.xml"/></Relationships>`,
			"xl/worksheets/sheet1.xml":   `<worksheet ` + ns + `><sheetData><row r="1"><c r="` + ref + `"><v>1</v></c></row></sheetData></worksheet>`,
		})
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "wide.xlsx"), book, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := (inputs.Options{}).Convert(filepath.Join(dir, "wide.xlsx")); err == nil || !strings.Contains(err.Error(), "cell "+ref+" is past the last column") {
			t.Errorf("cell %s: %v", ref, err)
		}
	}
}
