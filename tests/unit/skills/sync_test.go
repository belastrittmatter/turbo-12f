package skills

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/skills"
	"github.com/huyle-gradion/turbo-12f/tests/support/skillfix"
)

func sum(text string) string {
	h := sha256.Sum256([]byte(text))
	return hex.EncodeToString(h[:])
}

func wantRefusal(t *testing.T, err error, want string) {
	t.Helper()
	var skill *skills.Error
	if !errors.As(err, &skill) {
		t.Fatalf("want a *skills.Error, got %v", err)
	}
	if !strings.Contains(skill.Msg, want) {
		t.Errorf("message %q lacks %q", skill.Msg, want)
	}
}

func TestSyncKeepsOnlyTheIncludedFilesUnderThePath(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	result := w.mustSync(true)
	if !slices.Equal(result.Files, vitestFiles) || !result.Fetched {
		t.Fatalf("result = %+v", result)
	}
	if got := w.cacheEntries(); !slices.Equal(got, []string{"vitest@" + skillfix.Rev}) {
		t.Fatalf("the cache holds %v", got)
	}
	entries, _ := os.ReadDir(w.mount())
	if len(entries) != 1 || entries[0].Name() != "vitest" {
		t.Fatalf("the mount holds %v", entries)
	}
	if got := read(t, filepath.Join(w.skillDir(), "SKILL.md")); got != skillfix.SkillMD {
		t.Errorf("SKILL.md = %q", got)
	}
	if _, err := os.Stat(filepath.Join(w.skillDir(), "scripts")); !os.IsNotExist(err) {
		t.Error("an excluded folder was written")
	}
	info, _ := os.Stat(filepath.Join(w.skillDir(), "references", "api.md"))
	dir, _ := os.Stat(filepath.Join(w.skillDir(), "references"))
	mount, _ := os.Stat(w.mount())
	if info.Mode().Perm()&0o600 != 0o600 || info.Mode().Perm()&0o111 != 0 {
		t.Errorf("file mode = %v, want a plain readable file", info.Mode().Perm())
	}
	if dir.Mode().Perm()&0o700 != 0o700 || mount.Mode().Perm() != 0o755 {
		t.Errorf("dir modes = %v, mount %v", dir.Mode().Perm(), mount.Mode().Perm())
	}
}

func TestTheTreeHashIsOverSortedPathsAndFileHashes(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for rel, text := range map[string]string{"z.md": "z", "a.md": "a", "b/c.md": "c"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lines := "a.md\x00" + sum("a") + "\n" + "b/c.md\x00" + sum("c") + "\n" + "z.md\x00" + sum("z") + "\n"
	got, err := skills.TreeSHA256(root)
	if err != nil || got != sum(lines) {
		t.Fatalf("TreeSHA256 = %q, %v; want %s", got, err, sum(lines))
	}
	files, _ := skills.TreeFiles(root)
	if len(files) != 3 || files[1].Path != "b/c.md" || files[1].SHA256 != sum("c") {
		t.Errorf("TreeFiles = %v", files)
	}
}

func TestTheHashDoesNotDependOnArchiveOrderOrTimestamps(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	w.serveArchive(skillfix.Standard())
	first := w.mustSync(true).SHA256
	w.serveArchive(skillfix.Archive(skillfix.Top, skillfix.Reversed(skillfix.Files())))
	if err := os.Rename(w.cache, w.cache+".old"); err != nil {
		t.Fatal(err)
	}
	if got := w.mustSync(true).SHA256; got != first {
		t.Errorf("reordered archive hashes to %s, first %s", got, first)
	}
	if got := w.pinned("vitest"); got != first {
		t.Errorf("pin = %s, want %s", got, first)
	}
}

func TestACachedVerifiedSkillIsNotFetchedAgain(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	if !w.mustSync(true).Fetched {
		t.Fatal("the first sync must fetch")
	}
	w.serveArchive(nil)
	before := w.requests.Load()
	again := w.mustSync(false)
	if again.Fetched || !slices.Equal(again.Files, vitestFiles) {
		t.Errorf("second sync = %+v", again)
	}
	if w.requests.Load() != before {
		t.Error("a cached verified skill was fetched again")
	}
}

func TestAPinTheFetchedTreeMissesIsRefusedAndTheCacheKept(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	good := w.mustSync(true).SHA256
	skill := filepath.Join(w.skillDir(), "SKILL.md")
	if err := os.WriteFile(skill, []byte(skillfix.SkillMD+"tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	tampered, _ := skills.TreeSHA256(w.skillDir())
	zero := strings.Repeat("0", 64)
	w.writeProfile(skillfix.Vitest(skillfix.Pin(map[string]any{"sha256": zero})))
	_, err := w.sync(false)
	wantRefusal(t, err, good)
	wantRefusal(t, err, zero)
	wantRefusal(t, err, "--update-hashes")
	if got, _ := skills.TreeSHA256(w.skillDir()); got != tampered {
		t.Error("the refused sync replaced the cached tree")
	}
	if got := w.cacheEntries(); !slices.Equal(got, []string{"vitest@" + skillfix.Rev}) {
		t.Errorf("the cache holds %v (a scratch dir was left?)", got)
	}
	if got := w.pinned("vitest"); got != zero {
		t.Errorf("the profile pin became %s", got)
	}
}

func TestADriftedCacheIsReplacedByThePinnedTree(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	good := w.mustSync(true).SHA256
	if err := os.WriteFile(filepath.Join(w.skillDir(), "SKILL.md"), []byte("tampered\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(w.mount(), "intruder"), 0o755); err != nil {
		t.Fatal(err)
	}
	result := w.mustSync(false)
	if !result.Fetched {
		t.Error("a drifted skill was not fetched again")
	}
	if got, _ := skills.TreeSHA256(w.skillDir()); got != good {
		t.Errorf("the tree hashes to %s, want %s", got, good)
	}
	if _, err := os.Stat(filepath.Join(w.mount(), "intruder")); !os.IsNotExist(err) {
		t.Error("the intruder in the mount survived")
	}
}

func TestAMissingPinNeedsUpdateHashes(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	_, err := w.sync(false)
	wantRefusal(t, err, "--update-hashes")
	if _, statErr := os.Stat(w.mount()); !os.IsNotExist(statErr) {
		t.Error("an unpinned skill was installed")
	}
	if got := w.cacheEntries(); len(got) != 0 {
		t.Errorf("the cache holds %v", got)
	}
}

func TestUpdateHashesRewritesThePinsAndKeepsTheRest(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(`{"version": 1, "name": "p", "test_command": ["python3", "-m", "unittest"], "skills": {"vitest": ` +
		skillfix.Pin(map[string]any{"sha256": strings.Repeat("1", 64)}) + `}}`)
	if err := os.Chmod(w.profile, 0o640); err != nil {
		t.Fatal(err)
	}
	result := w.mustSync(true)
	if result.SHA256 == strings.Repeat("1", 64) {
		t.Fatal("the pin was not replaced")
	}
	want := "{\n" +
		"  \"version\": 1,\n" +
		"  \"name\": \"p\",\n" +
		"  \"test_command\": [\"python3\", \"-m\", \"unittest\"],\n" +
		"  \"skills\": {\n" +
		"    \"vitest\": {\n" +
		"      \"repo\": \"owner/name\",\n" +
		"      \"rev\": \"" + skillfix.Rev + "\",\n" +
		"      \"path\": \"skills/vitest\",\n" +
		"      \"include\": [\"SKILL.md\", \"references/**\"],\n" +
		"      \"roles\": [\"red\"],\n" +
		"      \"sha256\": \"" + result.SHA256 + "\"\n" +
		"    }\n" +
		"  }\n" +
		"}\n"
	// the pin JSON of skillfix has sorted keys; only the sha256 line and the layout are compared
	got := w.profileText()
	if !strings.Contains(got, "  \"test_command\": [\"python3\", \"-m\", \"unittest\"],\n") ||
		!strings.Contains(got, "      \"sha256\": \""+result.SHA256+"\"\n") ||
		!strings.HasPrefix(got, "{\n  \"version\": 1,\n  \"name\": \"p\",\n") || !strings.HasSuffix(got, "}\n") {
		t.Errorf("profile =\n%s\nlike\n%s", got, want)
	}
	if strings.Contains(got, strings.Repeat("1", 64)) {
		t.Error("the old pin is still in the profile")
	}
	info, _ := os.Stat(w.profile)
	if info.Mode().Perm() != 0o640 {
		t.Errorf("profile mode = %v, want 0640", info.Mode().Perm())
	}
	if again := w.mustSync(false); again.SHA256 != result.SHA256 || again.Fetched {
		t.Errorf("a plain sync after the update = %+v", again)
	}
}

func TestTheProfileIsRewrittenInPythonsLayoutWithTheKeysWhereTheyWere(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	pin := `{"repo": "owner/name", "rev": "` + skillfix.Rev + `", "path": "skills/vitest", "include": ["SKILL.md", "references/**"], "roles": ["red"]}`
	w.writeProfile(`{"zeta": 1, "version": 1, "skills": {"vitest": ` + pin + `}, "alpha": "\u00e9"}`)
	result := w.mustSync(true)
	want := "{\n" +
		"  \"zeta\": 1,\n" +
		"  \"version\": 1,\n" +
		"  \"skills\": {\n" +
		"    \"vitest\": {\n" +
		"      \"repo\": \"owner/name\",\n" +
		"      \"rev\": \"" + skillfix.Rev + "\",\n" +
		"      \"path\": \"skills/vitest\",\n" +
		"      \"include\": [\"SKILL.md\", \"references/**\"],\n" +
		"      \"roles\": [\"red\"],\n" +
		"      \"sha256\": \"" + result.SHA256 + "\"\n" +
		"    }\n" +
		"  },\n" +
		"  \"alpha\": \"\u00e9\"\n" +
		"}\n"
	if got := w.profileText(); got != want {
		t.Errorf("profile =\n%s\nwant\n%s", got, want)
	}
}

func TestTheProfileIsUntouchedWhenNothingChangesOrAPinFails(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	w.mustSync(true)
	before, err := os.Stat(w.profile)
	if err != nil {
		t.Fatal(err)
	}
	text := w.profileText()
	w.mustSync(true)
	if w.profileText() != text {
		t.Error("a sync that changed nothing rewrote the profile")
	}
	after, _ := os.Stat(w.profile)
	if !os.SameFile(before, after) {
		t.Error("a sync that changed nothing replaced the profile file")
	}
	// a second skill that fails: the first one's new pin must not be written either
	w.serveArchive(skillfix.Archive(skillfix.Top, skillfix.Files(), skillfix.Reg(skillfix.Top+"/../evil", "x")))
	two := skillfix.Profile([]string{"vitest", "other"}, map[string]string{
		"vitest": skillfix.Pin(map[string]any{"sha256": w.pinned("vitest")}),
		"other":  skillfix.Pin(map[string]any{"path": "skills/other", "include": []string{"SKILL.md"}}),
	})
	w.writeProfile(two)
	if _, err := w.sync(true); err == nil {
		t.Fatal("the failing pin was accepted")
	}
	if w.profileText() != two {
		t.Error("a failed sync rewrote the profile")
	}
}

func TestARefusedArchiveLeavesTheCacheUntouched(t *testing.T) {
	t.Parallel()
	base := skillfix.Top + "/skills/vitest"
	without := skillfix.Without(skillfix.Files(), "skills/")
	big := skillfix.Archive(skillfix.Top, []skillfix.File{
		{Name: "skills/vitest/SKILL.md", Data: skillfix.SkillMD},
		{Name: "skills/vitest/references/blob.md", Data: strings.Repeat("x", 4000)},
	})
	conflict := skillfix.Archive(skillfix.Top, append(skillfix.Files(), skillfix.File{Name: "skills/vitest/a", Data: "file"}),
		skillfix.Reg(base+"/a/b", "under a file"))
	for _, c := range []struct {
		label string
		data  []byte
		pin   string
		limit skills.Limits
		want  string
	}{
		{"unsafe member name", skillfix.Standard(skillfix.Reg(skillfix.Top+"/skills/vitest/../../evil", "x")), skillfix.Pin(nil), skills.Limits{}, "unsafe archive member name"},
		{"absolute member name", skillfix.Standard(skillfix.Reg("/etc/passwd", "x")), skillfix.Pin(nil), skills.Limits{}, "unsafe archive member name"},
		{"symlink in the skill", skillfix.Standard(skillfix.Special(base+"/references/link.md", tar.TypeSymlink, "/etc/passwd")), skillfix.Pin(nil), skills.Limits{}, "link, device or other special entry"},
		{"fifo in the skill", skillfix.Standard(skillfix.Special(base+"/references/fifo", tar.TypeFifo, "")), skillfix.Pin(nil), skills.Limits{}, "link, device or other special entry"},
		{"skill dir is a link", skillfix.Archive(skillfix.Top, without, skillfix.Special(base, tar.TypeSymlink, "../other")), skillfix.Pin(nil), skills.Limits{}, "link, device or other special entry"},
		{"duplicate member", skillfix.Standard(skillfix.Reg(base+"/references/api.md", "again")), skillfix.Pin(nil), skills.Limits{}, "appears twice"},
		{"two roots", skillfix.Standard(skillfix.Reg("second-root/x", "x")), skillfix.Pin(nil), skills.Limits{}, "more than one top-level entry"},
		{"nothing matches", skillfix.Standard(), skillfix.Pin(map[string]any{"include": []string{"*.txt"}}), skills.Limits{}, "nothing under"},
		{"no SKILL.md", skillfix.Standard(), skillfix.Pin(map[string]any{"include": []string{"references/**"}}), skills.Limits{}, "no SKILL.md matched"},
		{"garbage", []byte("not a tarball at all"), skillfix.Pin(nil), skills.Limits{}, "unreadable archive"},
		{"download cap", skillfix.Standard(), skillfix.Pin(nil), skills.Limits{Download: 100}, "the download is larger than 100 bytes"},
		{"unpacked cap", skillfix.Standard(), skillfix.Pin(nil), skills.Limits{Unpacked: 1000}, "the unpacked archive is larger than 1000 bytes"},
		{"file cap", big, skillfix.Pin(nil), skills.Limits{File: 1000}, "is larger than 1000 bytes"},
		{"selected cap", big, skillfix.Pin(nil), skills.Limits{Selected: 1000}, "the selected files are larger than 1000 bytes"},
		{"a file where a folder goes", conflict, skillfix.Pin(map[string]any{"include": []string{"**"}}), skills.Limits{}, "cannot lay out"},
		{"command file without a heading", skillfix.Archive(skillfix.Top, []skillfix.File{{Name: "c.md", Data: "words\n"}}), skillfix.WrapPin("c.md"), skills.Limits{}, "no heading"},
	} {
		t.Run(c.label, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.opt.Limits = c.limit
			w.serveArchive(c.data)
			w.writeProfile(skillfix.Vitest(c.pin))
			_, err := w.sync(true)
			wantRefusal(t, err, c.want)
			if got := w.cacheEntries(); len(got) != 0 {
				t.Errorf("the cache holds %v after a refused sync", got)
			}
		})
	}
}

func TestARefusedSyncKeepsWhatAnEarlierSkillInstalled(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	good := w.mustSync(true).SHA256
	w.serveArchive(skillfix.Standard(skillfix.Special(skillfix.Top+"/skills/other/SKILL.md", tar.TypeSymlink, "x")))
	w.writeProfile(skillfix.Profile([]string{"vitest", "other"}, map[string]string{
		"vitest": skillfix.Pin(map[string]any{"sha256": good}),
		"other":  skillfix.Pin(map[string]any{"path": "skills/other", "include": []string{"SKILL.md"}}),
	}))
	_, err := w.sync(true)
	wantRefusal(t, err, "link, device or other special entry")
	if got, _ := skills.TreeSHA256(w.skillDir()); got != good {
		t.Error("the installed skill changed")
	}
	if got := w.cacheEntries(); !slices.Equal(got, []string{"vitest@" + skillfix.Rev}) {
		t.Errorf("the cache holds %v", got)
	}
}

func TestAFailedDownloadOrGarbageIsASkillError(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	_, err := w.sync(true) // the server answers 404
	wantRefusal(t, err, "cannot fetch")
	wantRefusal(t, err, "HTTP Error 404")
	w.server.Close()
	_, err = w.sync(true) // nobody listens
	wantRefusal(t, err, "cannot fetch")
	w.opt.URL = "http://127.0.0.1:1/{repo}/{rev}"
	_, err = w.sync(true)
	wantRefusal(t, err, "cannot fetch")
	if got := w.cacheEntries(); len(got) != 0 {
		t.Errorf("the cache holds %v", got)
	}
}

func TestTheDownloadIsTheTemplateWithTheRepoAndRev(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	w.mustSync(true)
	if want := "/owner/name/tar.gz/" + skillfix.Rev; w.lastPath != want {
		t.Errorf("requested %q, want %q", w.lastPath, want)
	}
	if w.lastUA != "turbo-12f-skills" {
		t.Errorf("User-Agent = %q", w.lastUA)
	}
	if w.requests.Load() != 1 {
		t.Errorf("%d requests for one skill", w.requests.Load())
	}
}

func TestMalformedPinsInTheProfileAreRefusedBeforeSyncFetches(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	for label, profile := range map[string]string{
		"repo without a slash": skillfix.Vitest(skillfix.Pin(map[string]any{"repo": "no-slash"})),
		"rev is a branch":      skillfix.Vitest(skillfix.Pin(map[string]any{"rev": "main"})),
		"path with dotdot":     skillfix.Vitest(skillfix.Pin(map[string]any{"path": "../x"})),
		"empty include":        skillfix.Vitest(skillfix.Pin(map[string]any{"include": []string{}})),
		"short sha256":         skillfix.Vitest(skillfix.Pin(map[string]any{"sha256": "short"})),
		"wrap is a string":     skillfix.Vitest(skillfix.Pin(map[string]any{"wrap": "yes"})),
		"name escapes":         skillfix.Profile([]string{"../escape"}, map[string]string{"../escape": skillfix.Pin(nil)}),
		"the second is bad": skillfix.Profile([]string{"vitest", "bad"}, map[string]string{
			"vitest": skillfix.Pin(nil), "bad": skillfix.Pin(map[string]any{"repo": "x"})}),
	} {
		w.writeProfile(profile)
		_, err := w.sync(true)
		if _, ok := errors.AsType[*skills.Error](err); !ok {
			t.Errorf("%s: err = %v", label, err)
		}
	}
	if w.requests.Load() != 0 {
		t.Errorf("%d fetches before the pins were checked", w.requests.Load())
	}
	if got := w.cacheEntries(); len(got) != 0 {
		t.Errorf("the cache holds %v", got)
	}
}

func TestAProfileWithoutSkillsOrNotJSONIsRefused(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	for _, c := range []struct{ text, want string }{
		{`{"version": 1}`, "has no skills to sync"},
		{`{"skills": {}}`, "has no skills to sync"},
		{`{"skills": []}`, "has no skills to sync"},
		{`[1]`, "has no skills to sync"},
		{`{"skills": `, "is not valid JSON"},
		{"\xff\xfe", "is not valid JSON"},
	} {
		w.writeProfile(c.text)
		_, err := w.sync(true)
		wantRefusal(t, err, c.want)
	}
	if _, err := skills.Sync(filepath.Join(w.dir, "none.json"), w.cache, false, w.opt); err == nil {
		t.Error("a missing profile was accepted")
	}
}

func TestAPlantedLinkAtTheMountOrTheProfileIsReplacedNotFollowed(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	outside := filepath.Join(w.dir, "outside")
	w.write("outside/keep.txt", "keep\n")
	if err := os.MkdirAll(w.cache, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, w.mount()); err != nil {
		t.Fatal(err)
	}
	w.write("real-profile.json", skillfix.Vitest(skillfix.Pin(nil)))
	realProfile := filepath.Join(w.dir, "real-profile.json")
	if err := os.Symlink(realProfile, w.profile); err != nil {
		t.Fatal(err)
	}
	w.mustSync(true)
	if entries, _ := os.ReadDir(outside); len(entries) != 1 || entries[0].Name() != "keep.txt" {
		t.Errorf("the sync wrote through the planted mount link: %v", entries)
	}
	if info, err := os.Lstat(w.mount()); err != nil || !info.IsDir() {
		t.Errorf("the mount is still a link: %v %v", info, err)
	}
	if got := read(t, realProfile); strings.Contains(got, "sha256") {
		t.Error("the sync wrote through the planted profile link")
	}
	if info, _ := os.Lstat(w.profile); info.Mode()&os.ModeSymlink != 0 {
		t.Error("the profile is still a link")
	}
	if !strings.Contains(w.profileText(), "sha256") {
		t.Error("the pin was not written")
	}
}

func TestVerifyReturnsTheMountDirOrSaysToSync(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	result := w.mustSync(true)
	mount, err := skills.Verify(w.cache, "vitest", skillfix.Rev, result.SHA256)
	if err != nil || mount != w.mount() {
		t.Fatalf("Verify = %q, %v", mount, err)
	}
	_, err = skills.Verify(w.cache, "vitest", skillfix.OtherRev, result.SHA256)
	wantRefusal(t, err, "skills sync")
	_, err = skills.Verify(w.cache, "vitest", skillfix.Rev, strings.Repeat("0", 64))
	wantRefusal(t, err, "hashes to")
	_, err = skills.Verify(w.cache, "../vitest", skillfix.Rev, result.SHA256)
	wantRefusal(t, err, "not a valid name")
	_, err = skills.Verify(w.cache, "vitest", "main", result.SHA256)
	wantRefusal(t, err, "not a valid name")
}

func TestVerifyRefusesExtrasAndLinksInTheMount(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	result := w.mustSync(true)
	verify := func() error {
		_, err := skills.Verify(w.cache, "vitest", skillfix.Rev, result.SHA256)
		return err
	}
	if err := verify(); err != nil {
		t.Fatal(err)
	}
	refuse := func(label string) {
		t.Helper()
		if err := verify(); err == nil {
			t.Errorf("%s: Verify accepted it", label)
		}
	}
	skill := w.skillDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	must(os.Mkdir(filepath.Join(w.mount(), "intruder"), 0o755))
	refuse("an extra folder in the mount")
	must(os.Remove(filepath.Join(w.mount(), "intruder")))

	must(os.Symlink("/etc/passwd", filepath.Join(skill, "link")))
	refuse("a symlink in the skill")
	must(os.Remove(filepath.Join(skill, "link")))

	must(os.WriteFile(filepath.Join(skill, "extra.md"), []byte("added\n"), 0o644))
	refuse("an extra file")
	must(os.Remove(filepath.Join(skill, "extra.md")))

	// a link to a file with the same bytes keeps the hash, so only the link check refuses it
	api := filepath.Join(skill, "references", "api.md")
	copyOfAPI := filepath.Join(w.dir, "api.md")
	must(os.Rename(api, copyOfAPI))
	must(os.Symlink(copyOfAPI, api))
	refuse("a symlink with the right bytes")
	must(os.Remove(api))
	must(os.Rename(copyOfAPI, api))

	// a link to a folder: the mount and the skill folder themselves
	moved := filepath.Join(w.dir, "moved-skill")
	must(os.Rename(skill, moved))
	must(os.Symlink(moved, skill))
	refuse("a skill folder that is a link")
	must(os.Remove(skill))
	must(os.Rename(moved, skill))
	movedMount := filepath.Join(w.dir, "moved-mount")
	must(os.Rename(w.mount(), movedMount))
	must(os.Symlink(movedMount, w.mount()))
	refuse("a mount that is a link")
	must(os.Remove(w.mount()))
	must(os.Rename(movedMount, w.mount()))

	if err := verify(); err != nil {
		t.Errorf("the restored cache is refused: %v", err)
	}
	must(os.Remove(filepath.Join(skill, "SKILL.md")))
	refuse("a missing file")
}

func verifyAfterPlanting(t *testing.T, plant func(path string) error) error {
	t.Helper()
	w := newWorld(t)
	w.serveArchive(skillfix.Standard())
	w.writeProfile(skillfix.Vitest(skillfix.Pin(nil)))
	result := w.mustSync(true)
	if err := plant(filepath.Join(w.skillDir(), "references", "special")); err != nil {
		t.Skipf("cannot make the special file here: %v", err)
	}
	// a FIFO opened for reading would block forever: Verify must refuse it unread
	done := make(chan error, 1)
	go func() {
		_, err := skills.Verify(w.cache, "vitest", skillfix.Rev, result.SHA256)
		done <- err
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		t.Fatal("Verify blocked on a special file")
		return nil
	}
}

func TestVerifyRefusesAFIFOInTheSkillTree(t *testing.T) {
	t.Parallel()
	wantRefusal(t, verifyAfterPlanting(t, mkfifo), "not a regular file")
}

func TestVerifyRefusesADeviceInTheSkillTree(t *testing.T) {
	t.Parallel()
	// mknod needs privilege; without it the test is skipped, the FIFO test covers the same branch
	wantRefusal(t, verifyAfterPlanting(t, mknodChar), "not a regular file")
}

func TestTheCapsAreTheDocumentedOnes(t *testing.T) {
	t.Parallel()
	want := skills.Limits{Download: 256 << 20, Unpacked: 1 << 30, File: 8 << 20, Selected: 64 << 20}
	if skills.DefaultLimits != want {
		t.Errorf("DefaultLimits = %+v, want %+v", skills.DefaultLimits, want)
	}
	if skills.URL != "https://codeload.github.com/{repo}/tar.gz/{rev}" {
		t.Errorf("URL = %q", skills.URL)
	}
}
