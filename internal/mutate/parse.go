package mutate

import (
	"bufio"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
)

const msgLimit = 200

// ParseTestJSON reads `go test -json` output. It returns the tests that
// failed (top-level tests only, a failed subtest counts for its parent) and
// whether a package failed to build. A package that failed without any
// failed test (a crash, a panic outside a test) is returned as the test
// "<pkg>.(package)". pkgPrefix is cut off the front of package paths.
func ParseTestJSON(r io.Reader, pkgPrefix string) (failed []Kill, buildFailed bool, err error) {
	type event struct {
		Action, Package, Test, Output string
	}
	output := map[string][]string{}
	failedTests := map[string]bool{}
	failedPkgs := map[string]bool{}
	pkgOutput := map[string]string{}
	rel := func(pkg string) string { return strings.TrimPrefix(strings.TrimPrefix(pkg, pkgPrefix), "/") }
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var ev event
		if json.Unmarshal(sc.Bytes(), &ev) != nil {
			continue // not a test2json line (a go command error)
		}
		top, _, _ := strings.Cut(ev.Test, "/")
		id := rel(ev.Package) + "." + top
		switch {
		case ev.Action == "output" && ev.Test != "":
			output[id] = append(output[id], ev.Output)
		case ev.Action == "output":
			pkgOutput[ev.Package] += ev.Output
		case ev.Action == "fail" && ev.Test != "":
			failedTests[id] = true
		case ev.Action == "fail":
			failedPkgs[ev.Package] = true
		}
	}
	if err := sc.Err(); err != nil {
		return nil, false, err
	}
	pkgsWithFailedTest := map[string]bool{}
	for id := range failedTests {
		failed = append(failed, Kill{Test: id, Msg: failureMessage(output[id])})
		pkgsWithFailedTest[id[:strings.LastIndex(id, ".")]] = true
	}
	for pkg := range failedPkgs {
		if o := pkgOutput[pkg]; strings.Contains(o, "[build failed]") || strings.Contains(o, "[setup failed]") {
			buildFailed = true
		} else if !pkgsWithFailedTest[rel(pkg)] {
			failed = append(failed, Kill{Test: rel(pkg) + ".(package)", Msg: failureMessage([]string{pkgOutput[pkg]})})
		}
	}
	slices.SortFunc(failed, func(a, b Kill) int { return cmp.Compare(a.Test, b.Test) })
	return failed, buildFailed, nil
}

// failureMessage joins the informative output lines of a failed test and
// cuts them to a short message.
func failureMessage(lines []string) string {
	var keep []string
	for _, chunk := range lines {
		for l := range strings.SplitSeq(chunk, "\n") {
			l = strings.TrimSpace(l)
			if l == "" || strings.HasPrefix(l, "=== ") || strings.HasPrefix(l, "--- ") || l == "FAIL" || strings.HasPrefix(l, "FAIL\t") {
				continue
			}
			keep = append(keep, l)
		}
	}
	msg := strings.Join(keep, " | ")
	if len(msg) > msgLimit {
		msg = msg[:msgLimit]
	}
	return strings.ToValidUTF8(msg, "")
}

// Block is one line of a Go cover profile.
type Block struct {
	File                string // as written by the tool: <import path>/<file>
	StartLine, StartCol int
	EndLine, EndCol     int
	Statements, Count   int
}

// ParseCover reads a cover profile.
func ParseCover(r io.Reader) ([]Block, error) {
	var blocks []Block
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "mode:") {
			continue
		}
		var b Block
		before, after, ok := strings.CutLast(line, ":")
		if !ok {
			return nil, fmt.Errorf("bad cover line %q", line)
		}
		b.File = before
		if _, err := fmt.Sscanf(after, "%d.%d,%d.%d %d %d", &b.StartLine, &b.StartCol, &b.EndLine, &b.EndCol, &b.Statements, &b.Count); err != nil {
			return nil, fmt.Errorf("bad cover line %q: %w", line, err)
		}
		blocks = append(blocks, b)
	}
	return blocks, sc.Err()
}

func (b Block) contains(line, col int) bool {
	after := line > b.StartLine || (line == b.StartLine && col >= b.StartCol)
	before := line < b.EndLine || (line == b.EndLine && col < b.EndCol)
	return after && before
}

// key names a block without its count.
func (b Block) key() string {
	return b.File + ":" + strconv.Itoa(b.StartLine) + "." + strconv.Itoa(b.StartCol) + "," + strconv.Itoa(b.EndLine) + "." + strconv.Itoa(b.EndCol)
}

// Reaching returns the indexes of the profiles (one per test package)
// whose tests reach the code at file:line:col. A profile with no block of
// the file belongs to a test package that never links it and does not reach
// it. Code that a profile knows the file of but has no block for
// (declarations, signatures) cannot be judged, so every profile counts as
// reaching it and it is always run.
func Reaching(profiles [][]Block, file string, line, col int) []int {
	var hit []int
	for i, blocks := range profiles {
		known, inside, reached := false, false, false
		for _, b := range blocks {
			if b.File != file {
				continue
			}
			known = true
			if b.contains(line, col) {
				inside = true
				reached = reached || b.Count > 0
			}
		}
		switch {
		case known && !inside:
			all := make([]int, len(profiles))
			for j := range all {
				all[j] = j
			}
			return all
		case reached:
			hit = append(hit, i)
		}
	}
	return hit
}
