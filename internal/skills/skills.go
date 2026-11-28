// Package skills pins third-party skills: it fetches them once, hashes them, and mounts
// only what matches.
//
// Serves three of the 12 factors. Factor 2 (own your prompts): the skill text a worker reads
// is chosen by the project profile (repo, commit, the files to keep), never by whatever a
// product repo or a user directory happens to contain. Factor 3 (own your context window):
// `include` keeps a skill's scripts, hooks and agents out of the worker's reach, and a
// wrapped command file becomes a skill with generated frontmatter, so what the worker sees is
// exactly what is cached here. Factor 8 (tools are structured outputs): the runner calls
// Verify before every step that mounts a skill, so a cache that drifted from its pin stops
// the step instead of changing the prompt.
//
//	t12-adapter skills sync --profile-json .t12/project.json --cache <dir> [--update-hashes]
//
// For every entry of the profile's `skills` map it downloads
// https://codeload.github.com/<repo>/tar.gz/<rev>, keeps the members under `path` that match
// `include`, and installs them as <cache>/<name>@<rev>/<name>/. `<cache>/<name>@<rev>` is
// the directory the runner hands to omp as a skills custom directory (omp scans it one level
// deep), so it holds that one skill and nothing else. With `wrap`, `path` is one command file
// and the skill is a generated SKILL.md: frontmatter `name` and `description` (the file's own
// frontmatter description, else its first heading), then the command text without its own
// frontmatter.
//
// Nothing from the archive is ever executed, and nothing is extracted by a library: each
// kept member is a regular file whose bytes are written under a path this package built. The
// archive is refused when a member name is absolute or has a `..` part, and when a link,
// device or other special member is selected by `include` or sits on the skill's own path
// (links elsewhere in the repo are never read, so they cannot matter). Size caps bound the
// download, the unpacked archive and each file.
//
// The synced tree's hash is TreeSHA256: sha256 over the sorted lines
// "<relpath>\0<sha256 of the file>\n". A pinned `sha256` that the fetched tree does not match
// refuses the sync and leaves the cache untouched; `--update-hashes` writes the computed
// hashes into the profile instead (the way to pin a new rev). Verify re-hashes a cached skill.
//
// Globs are the blind worktree's (package workspace), so `references/**` matches everything
// under references and a literal `SKILL.md` matches only the root one. Host-side, like the
// other adapters. The core never imports it.
package skills

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/workspace"
)

// URL is where a pinned skill comes from; {repo} and {rev} are the pin's.
const URL = "https://codeload.github.com/{repo}/tar.gz/{rev}"

// Limits bound what one skill's archive may cost. A zero field means its default.
type Limits struct {
	Download, Unpacked, File, Selected int64
}

func (l Limits) filled() Limits {
	l.Download = orDefault(l.Download, DefaultLimits.Download)
	l.Unpacked = orDefault(l.Unpacked, DefaultLimits.Unpacked)
	l.File = orDefault(l.File, DefaultLimits.File)
	l.Selected = orDefault(l.Selected, DefaultLimits.Selected)
	return l
}

func orDefault(set, def int64) int64 {
	if set == 0 {
		return def
	}
	return set
}

// DefaultLimits are the caps of a real sync.
var DefaultLimits = Limits{Download: 256 << 20, Unpacked: 1 << 30, File: 8 << 20, Selected: 64 << 20}

// Options are what a sync reads from outside itself; the zero value is a real sync.
type Options struct {
	// URL is the download template with {repo} and {rev}; "" is the package URL.
	URL string
	// HTTP is nil for http.DefaultClient.
	HTTP   *http.Client
	Limits Limits
	// Timeout is how long a download may stall, 60 s when zero.
	Timeout time.Duration
}

func (o Options) withDefaults() Options {
	if o.URL == "" {
		o.URL = URL
	}
	if o.HTTP == nil {
		o.HTTP = http.DefaultClient
	}
	if o.Timeout == 0 {
		o.Timeout = 60 * time.Second
	}
	return o
}

var (
	nameRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)
	repoRE    = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	revRE     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sha256RE  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	headingRE = regexp.MustCompile(`^[ \t]{0,3}#{1,6}[ \t]+(.+?)(?:[ \t]+#+)?[ \t]*$`)
	fenceRE   = regexp.MustCompile("^[ \t]{0,3}(```|~~~)")
	frontRE   = regexp.MustCompile(`(?s)^---[ \t]*\r?\n(.*?\r?\n)?---[ \t]*(?:\r?\n|$)`)
)

// Error is a pin that is malformed, an archive that is unsafe, or a hash that does not match.
type Error struct{ Msg string }

func (e *Error) Error() string { return e.Msg }

func errf(format string, args ...any) error { return &Error{Msg: fmt.Sprintf(format, args...)} }

func repr(s string) string { return common.PyRepr(s) }

// File is one file of a skill tree.
type File struct{ Path, SHA256 string }

// TreeFiles are the files under root with their sha256, sorted. A link or any other
// non-regular entry is an error: a skill dir holds plain files.
func TreeFiles(root string) ([]File, error) {
	var found []File
	if err := walk(root, "", &found); err != nil {
		return nil, err
	}
	slices.SortFunc(found, func(a, b File) int { return strings.Compare(a.Path, b.Path) })
	return found, nil
}

func walk(folder, prefix string, found *[]File) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.Type()&fs.ModeSymlink != 0 {
			return errf("%s: links are not allowed in a skill", filepath.Join(folder, e.Name()))
		}
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		full := filepath.Join(folder, e.Name())
		if !e.Type().IsRegular() {
			return errf("%s: not a regular file", full)
		}
		sum, err := hashFile(full)
		if err != nil {
			return err
		}
		*found = append(*found, File{prefix + e.Name(), sum})
	}
	for _, e := range entries {
		if e.IsDir() {
			if err := walk(filepath.Join(folder, e.Name()), prefix+e.Name()+"/", found); err != nil {
				return err
			}
		}
	}
	return nil
}

func hashFile(path string) (string, error) {
	fh, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer fh.Close()
	h := sha256.New()
	if _, err := io.Copy(h, fh); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func treeHash(files []File) string {
	h := sha256.New()
	for _, f := range files {
		fmt.Fprintf(h, "%s\x00%s\n", f.Path, f.SHA256)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// TreeSHA256 is the sha256 over the sorted lines "<relpath>\0<sha256 of file>\n".
func TreeSHA256(root string) (string, error) {
	files, err := TreeFiles(root)
	if err != nil {
		return "", err
	}
	return treeHash(files), nil
}

// MountDir is the directory omp scans as a skills custom directory.
func MountDir(cache, name, rev string) string { return filepath.Join(cache, name+"@"+rev) }

// Verify is the cached skill's mount directory, `<cache>/<name>@<rev>`, when it holds exactly
// `<name>/` whose tree hashes to sha256. Any other state is an *Error that says to run the sync.
func Verify(cache, name, rev, sha256 string) (string, error) {
	if !nameRE.MatchString(name) || !revRE.MatchString(rev) {
		return "", errf("skill %s@%s: not a valid name and commit", repr(name), repr(rev))
	}
	mount := MountDir(cache, name, rev)
	fix := "run `t12-adapter skills sync`"
	short := name + "@" + rev[:12]
	if info, err := os.Lstat(mount); err != nil || !info.IsDir() {
		return "", errf("skill %s is not in the cache %s: %s", short, cache, fix)
	}
	entries, err := os.ReadDir(mount)
	if err != nil {
		return "", err
	}
	if len(entries) != 1 || entries[0].Name() != name {
		return "", errf("skill %s: %s must hold only %s/: %s", short, mount, name, fix)
	}
	skill := filepath.Join(mount, name)
	if info, err := os.Lstat(skill); err != nil || !info.IsDir() {
		return "", errf("skill %s: %s is not a directory: %s", short, skill, fix)
	}
	got, err := TreeSHA256(skill)
	if err != nil {
		return "", err
	}
	if got != sha256 {
		return "", errf("skill %s in %s hashes to %s, pinned %s: %s", short, cache, got, sha256, fix)
	}
	return mount, nil
}

// limited fails a read once the stream has given more than limit bytes.
type limited struct {
	r            io.Reader
	limit, count int64
	what         string
}

func (l *limited) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	l.count += int64(n)
	if l.count > l.limit {
		return 0, errf("%s is larger than %d bytes", l.what, l.limit)
	}
	return n, err
}

// parts are the names of an archive member's path, without empty and "." parts.
func parts(name string) ([]string, error) {
	if strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\\x00") {
		return nil, errf("unsafe archive member name %s", repr(name))
	}
	split := strings.Split(name, "/")
	if slices.Contains(split, "..") {
		return nil, errf("unsafe archive member name %s", repr(name))
	}
	var out []string
	for _, p := range split {
		if p != "" && p != "." {
			out = append(out, p)
		}
	}
	return out, nil
}

// Pin is one validated entry of the profile's `skills` map.
type Pin struct {
	Repo, Rev string
	// Path are the names of the skill's folder (or of the command file with Wrap) in the repo.
	Path    []string
	Include []string
	Wrap    bool
	// SHA256 is "" when the entry has no pin yet.
	SHA256 string
}

// ParsePin validates the profile entry `pin` of the skill `name`, a value of DecodeJSON.
func ParsePin(name string, pin any) (Pin, error) {
	where := "skill " + repr(name)
	if !nameRE.MatchString(name) {
		return Pin{}, errf("%s: name must match %s", where, nameRE)
	}
	obj, ok := pin.(*Object)
	if !ok {
		return Pin{}, errf("%s: must be an object", where)
	}
	get := func(key string) any { v, _ := obj.Get(key); return v }
	repo, _ := get("repo").(string)
	if !repoRE.MatchString(repo) {
		return Pin{}, errf("%s: repo must look like owner/name", where)
	}
	rev, _ := get("rev").(string)
	if !revRE.MatchString(rev) {
		return Pin{}, errf("%s: rev must be a 40-hex commit sha", where)
	}
	path, _ := get("path").(string)
	if path == "" || strings.HasPrefix(path, "/") || strings.Contains(path, "\\") ||
		slices.Contains(strings.Split(path, "/"), "..") {
		return Pin{}, errf("%s: path must be relative, without '..'", where)
	}
	wrap := false
	if v, present := obj.Get("wrap"); present {
		if wrap, ok = v.(bool); !ok {
			return Pin{}, errf("%s: wrap must be true or false", where)
		}
	}
	var include []string
	list, isList := []any{}, true
	if v, present := obj.Get("include"); present {
		list, isList = v.([]any)
	}
	for _, g := range list {
		s, isStr := g.(string)
		if !isStr || s == "" {
			isList = false
			break
		}
		if _, err := globs.Regex(s); err != nil {
			return Pin{}, errf("%s: include glob %s does not compile: %v", where, repr(s), err)
		}
		include = append(include, s)
	}
	if !isList || (!wrap && len(include) == 0) {
		return Pin{}, errf("%s: include must be a list of globs (not empty unless wrap)", where)
	}
	segments, err := parts(path)
	if err != nil {
		return Pin{}, err
	}
	if wrap && len(segments) == 0 {
		return Pin{}, errf("%s: a wrapped skill's path must be a file", where)
	}
	sum := ""
	if v := get("sha256"); v != nil {
		if sum, ok = v.(string); !ok || !sha256RE.MatchString(sum) {
			return Pin{}, errf("%s: sha256 must be 64 hex digits", where)
		}
	}
	return Pin{Repo: repo, Rev: rev, Path: segments, Include: include, Wrap: wrap, SHA256: sum}, nil
}

func isRegular(h *tar.Header) bool {
	switch h.Typeflag {
	case tar.TypeReg, tar.TypeRegA, tar.TypeCont, tar.TypeGNUSparse:
		return true
	}
	return false
}

// readFailure is an *Error the archive's streams raised (a size cap), else an unreadable archive.
func readFailure(name string, err error) error {
	if skill, ok := errors.AsType[*Error](err); ok {
		return skill
	}
	return errf("skill %s: unreadable archive: %v", repr(name), err)
}

func selectFiles(name string, tr *tar.Reader, pin Pin, lim Limits) (map[string][]byte, error) {
	path := pin.Path
	keep := workspace.Matcher(pin.Include)
	chosen := map[string][]byte{}
	var total int64
	prefix, seen := "", false
	for {
		member, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return chosen, nil
		}
		if err != nil && !errors.Is(err, tar.ErrInsecurePath) {
			return nil, readFailure(name, err)
		}
		if member.Typeflag == tar.TypeXGlobalHeader {
			continue
		}
		segments, err := parts(member.Name)
		if err != nil {
			return nil, err
		}
		if len(segments) == 0 {
			continue
		}
		if !seen {
			prefix, seen = segments[0], true
		} else if segments[0] != prefix {
			return nil, errf("archive has more than one top-level entry: %s and %s", repr(prefix), repr(segments[0]))
		}
		rest := segments[1:]
		shared := min(len(rest), len(path))
		if !slices.Equal(rest[:shared], path[:shared]) {
			continue
		}
		var sub []string
		if len(rest) > len(path) {
			sub = rest[len(path):]
		}
		var selected bool
		if pin.Wrap {
			selected = slices.Equal(rest, path)
		} else {
			selected = len(rest) >= len(path) && keep(strings.Join(sub, "/"))
		}
		onPath := len(rest) <= len(path)
		if !isRegular(member) && member.Typeflag != tar.TypeDir && (selected || onPath) {
			return nil, errf("archive member %s is a link, device or other special entry on or under the skill path", repr(member.Name))
		}
		if !isRegular(member) || !selected {
			continue
		}
		var rel string
		switch {
		case len(sub) > 0:
			rel = strings.Join(sub, "/")
		case len(path) > 0:
			rel = path[len(path)-1]
		default:
			return nil, errf("archive member %s: the top-level entry is not a directory", repr(member.Name))
		}
		if strings.IndexFunc(rel, func(r rune) bool { return r < 32 }) >= 0 {
			return nil, errf("archive member %s: control character in name", repr(member.Name))
		}
		if _, dup := chosen[rel]; dup {
			return nil, errf("archive member %s appears twice", repr(member.Name))
		}
		if member.Size > lim.File {
			return nil, errf("archive member %s is larger than %d bytes", repr(member.Name), lim.File)
		}
		total += member.Size
		if total > lim.Selected {
			return nil, errf("the selected files are larger than %d bytes", lim.Selected)
		}
		data, err := io.ReadAll(tr)
		if err != nil {
			return nil, readFailure(name, err)
		}
		chosen[rel] = data
	}
}

func isPySpace(r rune) bool { return unicode.IsSpace(r) || (r >= 0x1c && r <= 0x1f) }

// splitLines is Python's str.splitlines().
func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		switch r {
		case '\n', '\v', '\f', 0x1c, 0x1d, 0x1e, 0x85, 0x2028, 0x2029:
			lines = append(lines, s[start:i])
			start = i + size
		case '\r':
			lines = append(lines, s[start:i])
			start = i + 1
			if strings.HasPrefix(s[start:], "\n") {
				start++
			}
			i = start - size
		}
		i += size
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	return lines
}

// frontmatter is the simple `key: value` lines of a leading `---` block and the text after it.
func frontmatter(text string) (map[string]string, string) {
	match := frontRE.FindStringSubmatchIndex(text)
	keys := map[string]string{}
	if match == nil {
		return keys, text
	}
	if match[2] >= 0 {
		for _, line := range splitLines(text[match[2]:match[3]]) {
			key, value, found := strings.Cut(line, ":")
			if !found || key == "" || strings.HasPrefix(key, "#") {
				continue
			}
			if first, _ := utf8.DecodeRuneInString(key); isPySpace(first) {
				continue
			}
			keys[strings.TrimFunc(key, isPySpace)] = strings.Trim(strings.TrimFunc(value, isPySpace), "\"'")
		}
	}
	return keys, text[match[1]:]
}

// firstHeading is the first markdown heading outside a code fence, "" and false when none.
func firstHeading(body string) (string, bool) {
	fence := ""
	for _, line := range splitLines(body) {
		if marker := fenceRE.FindStringSubmatch(line); marker != nil {
			switch {
			case fence == marker[1]:
				fence = ""
			case fence == "":
				fence = marker[1]
			}
		} else if fence == "" {
			if heading := headingRE.FindStringSubmatch(line); heading != nil {
				return heading[1], true
			}
		}
	}
	return "", false
}

func notUTF8(data []byte) string {
	at := 0
	for at < len(data) {
		r, size := utf8.DecodeRune(data[at:])
		if r == utf8.RuneError && size <= 1 {
			return fmt.Sprintf("invalid byte 0x%02x at position %d", data[at], at)
		}
		at += size
	}
	return ""
}

func wrapped(name string, data []byte) ([]byte, error) {
	if bad := notUTF8(data); bad != "" {
		return nil, errf("skill %s: the command file is not UTF-8: %s", repr(name), bad)
	}
	meta, body := frontmatter(string(data))
	description, found := meta["description"], true
	if description == "" || strings.ContainsRune("|>", rune(description[0])) {
		description, found = firstHeading(body)
	}
	if !found {
		return nil, errf("skill %s: the command file has no heading or frontmatter description to describe it", repr(name))
	}
	return []byte("---\nname: " + name + "\ndescription: " + quote(description, false) +
		"\n---\n\n" + strings.TrimLeft(body, "\n")), nil
}

func checkSkillMD(name string, files map[string][]byte) error {
	data, ok := files["SKILL.md"]
	if !ok {
		return errf("skill %s: no SKILL.md matched under its path", repr(name))
	}
	if bad := notUTF8(data); bad != "" {
		return errf("skill %s: SKILL.md is not UTF-8: %s", repr(name), bad)
	}
	meta, _ := frontmatter(string(data))
	if meta["description"] == "" {
		return errf("skill %s: SKILL.md has no frontmatter description", repr(name))
	}
	if named, has := meta["name"]; has && named != name {
		return errf("skill %s: SKILL.md names itself %s", repr(name), repr(named))
	}
	return nil
}

// Build is the skill's files, by path relative to the skill, from the tar.gz stream: the
// members `pin` selects, or the one generated SKILL.md of a wrapped command file. Nothing is
// written; Layout does that.
func Build(name string, pin Pin, stream io.Reader, lim Limits) (map[string][]byte, error) {
	lim = lim.filled()
	gz, err := gzip.NewReader(&limited{r: stream, limit: lim.Download, what: "the download"})
	if err != nil {
		return nil, readFailure(name, err)
	}
	unpacked := &limited{r: gz, limit: lim.Unpacked, what: "the unpacked archive"}
	files, err := selectFiles(name, tar.NewReader(unpacked), pin, lim)
	if err != nil {
		return nil, err
	}
	where := strings.Join(pin.Path, "/")
	if pin.Wrap {
		if len(files) == 0 {
			return nil, errf("skill %s: %s is not in the archive", repr(name), where)
		}
		var data []byte
		for _, data = range files {
		}
		text, err := wrapped(name, data)
		if err != nil {
			return nil, err
		}
		files = map[string][]byte{"SKILL.md": text}
	}
	if len(files) == 0 {
		if where == "" {
			where = "."
		}
		quoted := make([]string, len(pin.Include))
		for i, g := range pin.Include {
			quoted[i] = repr(g)
		}
		return nil, errf("skill %s: nothing under %s matched [%s]", repr(name), where, strings.Join(quoted, ", "))
	}
	if err := checkSkillMD(name, files); err != nil {
		return nil, err
	}
	return files, nil
}

// Layout writes the skill's files under dest/name: regular files of mode 0644 in folders of
// 0755, at paths built here from names Build already checked. dest must be a new directory.
func Layout(dest, name string, files map[string][]byte) error {
	root := filepath.Join(dest, name)
	rels := make([]string, 0, len(files))
	for rel := range files {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	for _, rel := range rels {
		target := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return errf("skill %s: cannot lay out %s: %v", repr(name), repr(rel), err)
		}
		fh, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			_, err = fh.Write(files[rel])
			if closeErr := fh.Close(); err == nil {
				err = closeErr
			}
		}
		if err != nil {
			return errf("skill %s: cannot lay out %s: %v", repr(name), repr(rel), err)
		}
	}
	return nil
}

// stalls cancels the download when no byte arrived for the timeout.
type stalls struct {
	body    io.Reader
	timer   *time.Timer
	timeout time.Duration
}

func (s *stalls) Read(p []byte) (int, error) {
	n, err := s.body.Read(p)
	s.timer.Reset(s.timeout)
	return n, err
}

// fetchInto downloads and builds one skill in a scratch dir under cache. It returns the
// scratch dir, the skill's sorted files and its tree hash; the caller installs or removes it.
func fetchInto(name string, pin Pin, cache string, opt Options) (string, []string, string, error) {
	if err := os.MkdirAll(cache, 0o755); err != nil {
		return "", nil, "", err
	}
	scratch, err := os.MkdirTemp(cache, ".sync-")
	if err != nil {
		return "", nil, "", err
	}
	files, digest, err := download(name, pin, scratch, opt)
	if err != nil {
		os.RemoveAll(scratch)
		return "", nil, "", err
	}
	return scratch, files, digest, nil
}

func download(name string, pin Pin, scratch string, opt Options) ([]string, string, error) {
	address := strings.NewReplacer("{repo}", pin.Repo, "{rev}", pin.Rev).Replace(opt.URL)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	timer := time.AfterFunc(opt.Timeout, cancel)
	defer timer.Stop()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, "", errf("skill %s: cannot fetch %s: %v", repr(name), address, err)
	}
	req.Header.Set("User-Agent", "turbo-12f-skills")
	resp, err := opt.HTTP.Do(req)
	if err != nil {
		return nil, "", errf("skill %s: cannot fetch %s: %v", repr(name), address, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, "", errf("skill %s: cannot fetch %s: HTTP Error %d: %s",
			repr(name), address, resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	built, err := Build(name, pin, &stalls{body: resp.Body, timer: timer, timeout: opt.Timeout}, opt.Limits)
	if err != nil {
		return nil, "", err
	}
	if err := Layout(scratch, name, built); err != nil {
		return nil, "", err
	}
	tree, err := TreeFiles(filepath.Join(scratch, name))
	if err != nil {
		return nil, "", err
	}
	var files []string
	for _, f := range tree {
		files = append(files, f.Path)
	}
	return files, treeHash(tree), nil
}

// Result is one synced skill.
type Result struct {
	Name, Rev, SHA256 string
	Files             []string
	// Fetched is false when the cache already held the verified tree.
	Fetched bool
}

// Sync syncs every pin in the profile's `skills` into cache. A pinned hash the fetched tree
// misses is an *Error and leaves the cache as it was; with update the profile file gets the
// computed hashes instead. An entry already cached and verified is not fetched again.
func Sync(profileJSON, cache string, update bool, opt Options) ([]Result, error) {
	opt = opt.withDefaults()
	raw, err := os.ReadFile(profileJSON)
	if err != nil {
		return nil, err
	}
	doc, err := DecodeJSON(raw)
	if err != nil {
		return nil, errf("%s is not valid JSON: %v", profileJSON, err)
	}
	var pins *Object
	if root, ok := doc.(*Object); ok {
		pins, _ = root.vals["skills"].(*Object)
	}
	if pins == nil || len(pins.keys) == 0 {
		return nil, errf("%s has no skills to sync", profileJSON)
	}
	checked := make([]Pin, len(pins.keys))
	for i, name := range pins.keys {
		if checked[i], err = ParsePin(name, pins.vals[name]); err != nil {
			return nil, err
		}
	}
	var results []Result
	changed := false
	for i, name := range pins.keys {
		result, err := install(name, checked[i], cache, update, opt)
		if err != nil {
			return nil, err
		}
		entry := pins.vals[name].(*Object)
		if current, _ := entry.Get("sha256"); current != result.SHA256 {
			entry.Set("sha256", result.SHA256)
			changed = true
		}
		results = append(results, result)
	}
	if changed {
		if err := writeProfile(profileJSON, doc); err != nil {
			return nil, err
		}
	}
	return results, nil
}

// cached is the files of the skill when the cache holds it verified against the pin's hash.
func cached(name string, pin Pin, cache string) ([]string, error) {
	if pin.SHA256 == "" {
		return nil, nil
	}
	mount, err := Verify(cache, name, pin.Rev, pin.SHA256)
	if _, ok := errors.AsType[*Error](err); ok {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	tree, err := TreeFiles(filepath.Join(mount, name))
	if err != nil {
		return nil, err
	}
	files := []string{}
	for _, f := range tree {
		files = append(files, f.Path)
	}
	return files, nil
}

// install leaves the skill in the cache, fetching it unless the cache already holds the
// pinned tree. A tree that misses its pin, or a skill with none, is refused before the
// cache changes, unless update allows it.
func install(name string, pin Pin, cache string, update bool, opt Options) (Result, error) {
	files, err := cached(name, pin, cache)
	if err != nil {
		return Result{}, err
	}
	if files != nil {
		return Result{Name: name, Rev: pin.Rev, SHA256: pin.SHA256, Files: files}, nil
	}
	scratch, files, digest, err := fetchInto(name, pin, cache, opt)
	if err != nil {
		return Result{}, err
	}
	switch {
	case pin.SHA256 != "" && digest != pin.SHA256 && !update:
		err = errf("skill %s@%s: the fetched tree hashes to %s, pinned %s; refusing it (--update-hashes to re-pin)",
			repr(name), pin.Rev[:12], digest, pin.SHA256)
	case pin.SHA256 == "" && !update:
		err = errf("skill %s has no sha256 pin; the tree hashes to %s (--update-hashes to write it)", repr(name), digest)
	}
	mount := MountDir(cache, name, pin.Rev)
	if err == nil {
		os.RemoveAll(mount)
		if err = os.Chmod(scratch, 0o755); err == nil {
			err = os.Rename(scratch, mount)
		}
	}
	if err != nil {
		os.RemoveAll(scratch)
		return Result{}, err
	}
	return Result{Name: name, Rev: pin.Rev, SHA256: digest, Files: files, Fetched: true}, nil
}

// writeProfile replaces the file with the dumped profile, keeping its permission bits.
func writeProfile(path string, profile any) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	mode := info.Mode() & (os.ModePerm | os.ModeSetuid | os.ModeSetgid | os.ModeSticky)
	return store.AtomicWrite(path, []byte(Dump(profile)+"\n"), mode)
}
