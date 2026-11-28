package qc

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

type AddedLine struct {
	Path string
	Line int
	Text string
}

const droppedMarker = "bytes dropped from the middle of the output"

func AddedLines(dir, base, commit string) ([]AddedLine, error) {
	out, err := gitio.Run(dir, "-c", "core.quotepath=false", "diff", "-U0", "--no-color", "--no-renames",
		"--src-prefix=a/", "--dst-prefix=b/", base, commit)
	if err != nil {
		return nil, err
	}
	if strings.Contains(out, droppedMarker) {
		return nil, fmt.Errorf("the diff from %.12s to %.12s is too large to scan", base, commit)
	}
	return parseAdded(out), nil
}

func parseAdded(diff string) []AddedLine {
	var added []AddedLine
	path := ""
	oldLeft, newLeft, newLine := 0, 0, 0
	for line := range strings.SplitSeq(diff, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if oldLeft > 0 || newLeft > 0 {
			switch {
			case strings.HasPrefix(line, "-"):
				oldLeft--
			case strings.HasPrefix(line, "+"):
				if path != "" {
					added = append(added, AddedLine{Path: path, Line: newLine, Text: line[1:]})
				}
				newLeft--
				newLine++
			case strings.HasPrefix(line, " "):
				oldLeft--
				newLeft--
				newLine++
			}
			continue
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			path = ""
		case strings.HasPrefix(line, "+++ "):
			path = gitio.DiffPath(strings.TrimPrefix(line, "+++ "))
		case strings.HasPrefix(line, "@@ "):
			oldLeft, newLeft, newLine = hunk(line)
		}
	}
	return added
}

func hunk(header string) (oldCount, newCount, first int) {
	fields := strings.Fields(header)
	if len(fields) < 3 {
		return 0, 0, 0
	}
	_, oc := rangeOf(strings.TrimPrefix(fields[1], "-"))
	first, newCount = rangeOf(strings.TrimPrefix(fields[2], "+"))
	return oc, newCount, first
}

func rangeOf(s string) (start, count int) {
	a, b, hasCount := strings.Cut(s, ",")
	start, _ = strconv.Atoi(a)
	count = 1
	if hasCount {
		count, _ = strconv.Atoi(b)
	}
	return start, count
}
