package skills

import (
	"archive/tar"
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/skills"
	"github.com/huyle-gradion/turbo-12f/tests/support/skillfix"
)

func pinOf(t *testing.T, name, text string) skills.Pin {
	t.Helper()
	raw, err := skills.DecodeJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	pin, err := skills.ParsePin(name, raw)
	if err != nil {
		t.Fatal(err)
	}
	return pin
}

func buildWith(t *testing.T, data []byte, pin string, lim skills.Limits) (map[string][]byte, error) {
	t.Helper()
	if lim == (skills.Limits{}) {
		lim = skills.DefaultLimits
	}
	return skills.Build("vitest", pinOf(t, "vitest", pin), bytes.NewReader(data), lim)
}

func built(t *testing.T, data []byte, pin string) map[string][]byte {
	t.Helper()
	files, err := buildWith(t, data, pin, skills.Limits{})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	return files
}

// refused is the message of the *skills.Error that Build must return.
func refused(t *testing.T, data []byte, pin string) string {
	t.Helper()
	_, err := buildWith(t, data, pin, skills.Limits{})
	return refusal(t, err)
}

func refusal(t *testing.T, err error) string {
	t.Helper()
	var skill *skills.Error
	if !errors.As(err, &skill) {
		t.Fatalf("want a *skills.Error, got %v", err)
	}
	return skill.Msg
}

func wantContains(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Errorf("message %q lacks %q", got, want)
	}
}

func names(files map[string][]byte) []string {
	var out []string
	for name := range files {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

var vitestFiles = []string{"SKILL.md", "references/api.md", "references/deep/mock.md"}

func TestOnlyTheIncludedFilesUnderThePathAreKept(t *testing.T) {
	t.Parallel()
	files := built(t, skillfix.Standard(), skillfix.Pin(nil))
	if got := names(files); !slices.Equal(got, vitestFiles) {
		t.Fatalf("files = %v, want %v", got, vitestFiles)
	}
	if string(files["SKILL.md"]) != skillfix.SkillMD || string(files["references/api.md"]) != "api\n" {
		t.Errorf("file contents changed: %q", files)
	}
}

func TestTheRootPathAndLiteralGlobsFollowTheWorkspaceMatcher(t *testing.T) {
	t.Parallel()
	repo := []skillfix.File{{Name: "SKILL.md", Data: skillfix.SkillMD}, {Name: "docs/SKILL.md", Data: "nested\n"},
		{Name: "x.txt", Data: "x\n"}}
	files := built(t, skillfix.Archive(skillfix.Top, repo), skillfix.Pin(map[string]any{"path": ".", "include": []string{"SKILL.md"}}))
	if got := names(files); !slices.Equal(got, []string{"SKILL.md"}) {
		t.Fatalf("files = %v, want only the root SKILL.md", got)
	}
}

func TestAGlobalHeaderAndTheTopDirectoryAreNotMembers(t *testing.T) {
	t.Parallel()
	// every archive of skillfix starts with codeload's pax global header; it must not count
	// as a second top-level entry
	files := built(t, skillfix.Standard(), skillfix.Pin(nil))
	if len(files) != 3 {
		t.Fatalf("files = %v", names(files))
	}
}

func TestACommandFileIsWrappedIntoASkill(t *testing.T) {
	t.Parallel()
	pin := skillfix.WrapPin(".claude/commands/security-review.md")
	files, err := skills.Build("security-review-anthropic", pinOf(t, "security-review-anthropic", pin),
		bytes.NewReader(skillfix.Standard()), skills.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(files); !slices.Equal(got, []string{"SKILL.md"}) {
		t.Fatalf("files = %v", got)
	}
	want := "---\nname: security-review-anthropic\ndescription: \"old words\"\n---\n\n" +
		"You are a reviewer.\n\n# Security Review\n\nLook for bugs.\n"
	if string(files["SKILL.md"]) != want {
		t.Errorf("SKILL.md =\n%q\nwant\n%q", files["SKILL.md"], want)
	}
}

func wrappedDescription(t *testing.T, command string) string {
	t.Helper()
	data := skillfix.Archive(skillfix.Top, []skillfix.File{{Name: "c.md", Data: command}})
	files, err := skills.Build("cmd", pinOf(t, "cmd", skillfix.WrapPin("c.md")), bytes.NewReader(data), skills.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(string(files["SKILL.md"]), "\n")[2]
}

func TestAWrappedDescriptionPrefersTheFrontmatterThenAHeadingOutsideFences(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ command, want string }{
		{"```\n# Example output\n```\n~~~\n# Also an example\n~~~\n## Real *Heading* ##\ntext\n", `description: "Real *Heading*"`},
		{"# C# notes\n", `description: "C# notes"`},
		{"---\ndescription: Does the review\n---\n# Vuln 1\n", `description: "Does the review"`},
		{"---\ndescription: |\n  multi\n---\n# Title\n", `description: "Title"`},
		{"---\r\ndescription: 'It: works \"fine\"'\r\n---\r\nbody\r\n", `description: "It: works \"fine"`},
		{"# Caf\u00e9\n", "description: \"Caf\u00e9\""},
	} {
		if got := wrappedDescription(t, c.command); got != c.want {
			t.Errorf("%q: got %s, want %s", c.command, got, c.want)
		}
	}
}

func TestACommandFileWithoutAHeadingOrDescriptionIsRefused(t *testing.T) {
	t.Parallel()
	data := skillfix.Archive(skillfix.Top, []skillfix.File{{Name: "c.md", Data: "just words\n```\n# fenced\n```\n"}})
	wantContains(t, refused(t, data, skillfix.WrapPin("c.md")), "no heading")
}

func TestANonUTF8CommandFileIsRefused(t *testing.T) {
	t.Parallel()
	data := skillfix.Archive(skillfix.Top, []skillfix.File{{Name: "c.md", Data: "# caf\xe9\n"}})
	wantContains(t, refused(t, data, skillfix.WrapPin("c.md")), "the command file is not UTF-8")
}

func TestAWrappedPathThatIsNotInTheArchiveIsRefused(t *testing.T) {
	t.Parallel()
	wantContains(t, refused(t, skillfix.Standard(), skillfix.WrapPin("nope.md")), "is not in the archive")
}

func TestALinkElsewhereInTheRepoIsNeverRead(t *testing.T) {
	t.Parallel()
	data := skillfix.Standard(
		skillfix.Special(skillfix.Top+"/CLAUDE.md", tar.TypeSymlink, "README.md"),
		skillfix.Special(skillfix.Top+"/skills/vitest/scripts/link", tar.TypeSymlink, "/etc/passwd"),
		skillfix.Special(skillfix.Top+"/skills/other/dev", tar.TypeChar, ""))
	if got := names(built(t, data, skillfix.Pin(nil))); !slices.Equal(got, vitestFiles) {
		t.Fatalf("files = %v, want %v", got, vitestFiles)
	}
}

func TestLinksAndDevicesOnTheSkillPathAreRefused(t *testing.T) {
	t.Parallel()
	base := skillfix.Top + "/skills/vitest"
	const want = "link, device or other special entry"
	under := map[string]skillfix.Entry{
		"symlink in references":      skillfix.Special(base+"/references/link.md", tar.TypeSymlink, "/etc/passwd"),
		"hardlink in references":     skillfix.Special(base+"/references/hard.md", tar.TypeLink, skillfix.Top+"/README.md"),
		"device in references":       skillfix.Special(base+"/references/dev", tar.TypeChar, ""),
		"block device in references": skillfix.Special(base+"/references/blk", tar.TypeBlock, ""),
		"fifo in references":         skillfix.Special(base+"/references/fifo", tar.TypeFifo, ""),
		"SKILL.md is a link":         skillfix.Special(base+"/SKILL.md", tar.TypeSymlink, "../other/SKILL.md"),
	}
	onPath := map[string]skillfix.Entry{
		"the skill dir is a link":         skillfix.Special(base, tar.TypeSymlink, "../other"),
		"a parent of the path is a link":  skillfix.Special(skillfix.Top+"/skills", tar.TypeSymlink, "elsewhere"),
		"a parent of the path is a fifo":  skillfix.Special(skillfix.Top+"/skills", tar.TypeFifo, ""),
		"the skill dir is a hard link":    skillfix.Special(base, tar.TypeLink, skillfix.Top+"/README.md"),
		"the skill dir is a block device": skillfix.Special(base, tar.TypeBlock, ""),
	}
	without := skillfix.Without(skillfix.Files(), "skills/")
	for label, entry := range under {
		files := skillfix.Files()
		if strings.HasPrefix(label, "SKILL.md") {
			files = without
		}
		t.Run(label, func(t *testing.T) {
			wantContains(t, refused(t, skillfix.Archive(skillfix.Top, files, entry), skillfix.Pin(nil)), want)
		})
	}
	for label, entry := range onPath {
		t.Run(label, func(t *testing.T) {
			wantContains(t, refused(t, skillfix.Archive(skillfix.Top, without, entry), skillfix.Pin(nil)), want)
		})
	}
}

func TestUnsafeMemberNamesAreRefused(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		skillfix.Top + "/skills/vitest/../../evil",
		"/etc/passwd",
		skillfix.Top + "/skills/vitest/references/..",
		skillfix.Top + "\\evil",
		"../escape",
		skillfix.Top + "/skills/other/..",
	} {
		t.Run(name, func(t *testing.T) {
			data := skillfix.Standard(skillfix.Reg(name, "x"))
			wantContains(t, refused(t, data, skillfix.Pin(nil)), "unsafe archive member name")
		})
	}
}

func TestAControlCharacterInASelectedNameIsRefused(t *testing.T) {
	t.Parallel()
	data := skillfix.Standard(skillfix.Reg(skillfix.Top+"/skills/vitest/references/a\x01b.md", "x"))
	wantContains(t, refused(t, data, skillfix.Pin(nil)), "control character in name")
	// a control character in a name nobody selects is not read
	data = skillfix.Standard(skillfix.Reg(skillfix.Top+"/README\x01.md", "x"))
	built(t, data, skillfix.Pin(nil))
}

func TestDuplicateMembersAreRefused(t *testing.T) {
	t.Parallel()
	data := skillfix.Standard(skillfix.Reg(skillfix.Top+"/skills/vitest/references/api.md", "again"))
	wantContains(t, refused(t, data, skillfix.Pin(nil)), "appears twice")
	// the same file under two spellings of one path
	data = skillfix.Standard(skillfix.Reg(skillfix.Top+"/skills/./vitest//references/api.md", "again"))
	wantContains(t, refused(t, data, skillfix.Pin(nil)), "appears twice")
}

func TestTheSkillMustHaveADescriptionAndItsOwnName(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ text, message string }{
		{"# no frontmatter\n", "no frontmatter description"},
		{"---\nname: vitest\n---\n", "no frontmatter description"},
		{"---\nname: other\ndescription: d\n---\n", "names itself 'other'"},
	} {
		repo := []skillfix.File{{Name: "skills/vitest/SKILL.md", Data: c.text}}
		wantContains(t, refused(t, skillfix.Archive(skillfix.Top, repo), skillfix.Pin(nil)), c.message)
	}
	repo := []skillfix.File{{Name: "skills/vitest/references/a.md", Data: "a\n"}}
	wantContains(t, refused(t, skillfix.Archive(skillfix.Top, repo), skillfix.Pin(nil)), "no SKILL.md matched")
	repo = []skillfix.File{{Name: "skills/vitest/SKILL.md", Data: "---\ndescription: caf\xe9\n---\n"}}
	wantContains(t, refused(t, skillfix.Archive(skillfix.Top, repo), skillfix.Pin(nil)), "SKILL.md is not UTF-8")
}

func TestAnArchiveWithNothingMatchingOrTwoRootsIsRefused(t *testing.T) {
	t.Parallel()
	repo := []skillfix.File{{Name: "skills/vitest/notes.txt", Data: "n\n"}}
	wantContains(t, refused(t, skillfix.Archive(skillfix.Top, repo), skillfix.Pin(map[string]any{"include": []string{"*.md"}})), "nothing under")
	two := skillfix.Standard(skillfix.Reg("second-root/x", "x"))
	wantContains(t, refused(t, two, skillfix.Pin(nil)), "more than one top-level entry")
}

func TestGarbageAndATruncatedDownloadAreUnreadable(t *testing.T) {
	t.Parallel()
	wantContains(t, refused(t, []byte("not a tarball at all"), skillfix.Pin(nil)), "unreadable archive")
	good := skillfix.Standard()
	wantContains(t, refused(t, good[:len(good)/2], skillfix.Pin(nil)), "unreadable archive")
	wantContains(t, refused(t, skillfix.Gzip([]byte("gzip holds no tar")), skillfix.Pin(nil)), "unreadable archive")
}

func TestTheSizeCapsAreEnforced(t *testing.T) {
	t.Parallel()
	big := skillfix.Archive(skillfix.Top, []skillfix.File{
		{Name: "skills/vitest/SKILL.md", Data: skillfix.SkillMD},
		{Name: "skills/vitest/references/blob.md", Data: strings.Repeat("x", 4000)},
	})
	for _, c := range []struct {
		label string
		data  []byte
		lim   skills.Limits
		want  string
	}{
		{"download", skillfix.Standard(), skills.Limits{Download: 40}, "the download is larger than 40 bytes"},
		{"unpacked", skillfix.Standard(), skills.Limits{Unpacked: 600}, "the unpacked archive is larger than 600 bytes"},
		{"one file", big, skills.Limits{File: 1000}, "is larger than 1000 bytes"},
		{"selected files", big, skills.Limits{Selected: 1000}, "the selected files are larger than 1000 bytes"},
	} {
		t.Run(c.label, func(t *testing.T) {
			_, err := buildWith(t, c.data, skillfix.Pin(nil), c.lim)
			wantContains(t, refusal(t, err), c.want)
		})
	}
	// at the cap is fine
	if _, err := buildWith(t, big, skillfix.Pin(nil), skills.Limits{File: 4000, Selected: 4000 + int64(len(skillfix.SkillMD))}); err != nil {
		t.Errorf("a file exactly at the cap was refused: %v", err)
	}
}

func TestMalformedPinsAreRefusedBeforeAnyFetch(t *testing.T) {
	t.Parallel()
	for label, pin := range map[string]string{
		"repo without a slash":  skillfix.Pin(map[string]any{"repo": "no-slash"}),
		"rev is a branch":       skillfix.Pin(map[string]any{"rev": "main"}),
		"rev in capitals":       skillfix.Pin(map[string]any{"rev": strings.Repeat("A", 40)}),
		"path with dotdot":      skillfix.Pin(map[string]any{"path": "../x"}),
		"path inside dotdot":    skillfix.Pin(map[string]any{"path": "a/../x"}),
		"absolute path":         skillfix.Pin(map[string]any{"path": "/abs"}),
		"backslash path":        skillfix.Pin(map[string]any{"path": "a\\b"}),
		"NUL in the path":       `{"repo": "o/n", "rev": "` + skillfix.Rev + `", "path": "a\u0000b", "include": ["*"]}`,
		"empty path":            skillfix.Pin(map[string]any{"path": ""}),
		"no path":               skillfix.Pin(map[string]any{"path": nil}),
		"empty include":         skillfix.Pin(map[string]any{"include": []string{}}),
		"no include":            skillfix.Pin(map[string]any{"include": nil}),
		"empty glob":            skillfix.Pin(map[string]any{"include": []string{""}}),
		"include is a string":   skillfix.Pin(map[string]any{"include": "SKILL.md"}),
		"glob does not compile": skillfix.Pin(map[string]any{"include": []string{"[z-a]"}}),
		"short sha256":          skillfix.Pin(map[string]any{"sha256": "short"}),
		"upper sha256":          skillfix.Pin(map[string]any{"sha256": strings.Repeat("A", 64)}),
		"wrap is a string":      skillfix.Pin(map[string]any{"wrap": "yes"}),
		"wrap at the root":      skillfix.Pin(map[string]any{"wrap": true, "path": ".", "include": nil}),
		"not an object":         `["owner/name"]`,
	} {
		t.Run(label, func(t *testing.T) {
			raw, err := skills.DecodeJSON([]byte(pin))
			if err != nil {
				t.Fatal(err)
			}
			_, err = skills.ParsePin("vitest", raw)
			refusal(t, err)
		})
	}
	raw, _ := skills.DecodeJSON([]byte(skillfix.Pin(nil)))
	for _, name := range []string{"../escape", "", "-x", "a b", "a/b", ".hidden"} {
		_, err := skills.ParsePin(name, raw)
		wantContains(t, refusal(t, err), "name must match")
	}
}

func TestAValidPinIsParsedWithItsPathNormalised(t *testing.T) {
	t.Parallel()
	pin := pinOf(t, "vitest", skillfix.Pin(map[string]any{"path": "./skills//vitest/", "sha256": strings.Repeat("0", 64)}))
	if !slices.Equal(pin.Path, []string{"skills", "vitest"}) || pin.SHA256 != strings.Repeat("0", 64) || pin.Wrap {
		t.Errorf("pin = %+v", pin)
	}
	root := pinOf(t, "vitest", skillfix.Pin(map[string]any{"path": "."}))
	if len(root.Path) != 0 {
		t.Errorf("root path = %v", root.Path)
	}
	wrap := pinOf(t, "cmd", skillfix.WrapPin("a/b.md"))
	if !wrap.Wrap || len(wrap.Include) != 0 {
		t.Errorf("wrapped pin = %+v", wrap)
	}
}
