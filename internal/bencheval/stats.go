package bencheval

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
)

type MetricSpread struct {
	Count  int
	Median float64
	P25    float64
	P75    float64
	IQR    float64
}

type RunRecord struct {
	Status     string
	Passed     bool
	Arm        string
	Harness    string
	Task       string
	Request    string
	ElapsedS   float64
	HasElapsed bool
	Tokens     int
	HasTokens  bool
}

type GroupStats struct {
	Task     string
	Harness  string
	Trials   int
	Passed   int
	NotRun   int
	K        int
	PassAt1  float64
	PassAtK  float64
	PassPowK float64
	Elapsed  MetricSpread
	Tokens   MetricSpread
}

type Summary struct {
	K       int
	Overall GroupStats
	Groups  []GroupStats
}

func PassAtK(n, c, k int) float64 {
	if n <= 0 || k <= 0 || k > n || c <= 0 {
		return 0
	}
	if c >= n || n-c < k {
		return 1
	}
	miss := 1.0
	for i := range k {
		miss *= float64(n-c-i) / float64(n-i)
	}
	return 1 - miss
}

func PassPowK(n, c, k int) float64 {
	if n <= 0 || k <= 0 || c <= 0 {
		return 0
	}
	if c >= n {
		return 1
	}
	return math.Pow(float64(c)/float64(n), float64(k))
}

func Spread(values []float64) MetricSpread {
	sorted := make([]float64, 0, len(values))
	for _, v := range values {
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			sorted = append(sorted, v)
		}
	}
	if len(sorted) == 0 {
		return MetricSpread{}
	}
	slices.Sort(sorted)
	if len(sorted) == 1 {
		v := sorted[0]
		return MetricSpread{Count: 1, Median: v, P25: v, P75: v, IQR: 0}
	}
	p25 := quantile(sorted, 0.25)
	med := quantile(sorted, 0.5)
	p75 := quantile(sorted, 0.75)
	return MetricSpread{Count: len(sorted), Median: med, P25: p25, P75: p75, IQR: p75 - p25}
}

func quantile(sorted []float64, q float64) float64 {
	pos := q * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo] + frac*(sorted[hi]-sorted[lo])
}

func SumRequestTokens(eventsPath string) (int, error) {
	f, err := os.Open(eventsPath)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	type sessionEvent struct {
		Type   string `json:"type"`
		Detail struct {
			Usage []record.SessionUsage `json:"usage"`
		} `json:"detail"`
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	total := 0
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev sessionEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			return 0, fmt.Errorf("%s line %d: %w", eventsPath, lineNo, err)
		}
		if ev.Type != record.EvSession {
			continue
		}
		for _, u := range ev.Detail.Usage {
			total += u.Input + u.Output + u.CacheRead + u.CacheWrite
		}
	}
	if err := sc.Err(); err != nil {
		return 0, err
	}
	return total, nil
}

func ParseBaselineLog(r io.Reader) ([]RunRecord, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	var runs []RunRecord
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		rest, ok := strings.CutPrefix(line, "bench: ")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) == 0 {
			continue
		}
		status := fields[0]
		if status != "pass" && status != "fail" && status != "not-run" {
			continue
		}
		rec := RunRecord{Status: status, Passed: status == "pass"}
		for _, tok := range fields[1:] {
			k, v, hasEq := strings.Cut(tok, "=")
			if !hasEq {
				continue
			}
			switch k {
			case "arm":
				rec.Arm = v
			case "harness":
				rec.Harness = v
			case "task":
				rec.Task = normalizeTaskName(status, v)
			case "request":
				rec.Request = v
			case "elapsed":
				raw := strings.TrimSuffix(v, "s")
				if sec, err := strconv.ParseFloat(raw, 64); err == nil {
					rec.ElapsedS = sec
					rec.HasElapsed = true
				}
			case "tokens":
				if n, err := strconv.Atoi(v); err == nil {
					rec.Tokens = n
					rec.HasTokens = true
				}
			}
		}
		if rec.Harness == "" && rec.Arm != "" {
			rec.Harness = harnessFromArm(rec.Arm)
		}
		runs = append(runs, rec)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return runs, nil
}

func normalizeTaskName(status, raw string) string {
	if status == "not-run" && strings.HasSuffix(raw, ".json") {
		return strings.TrimSuffix(filepath.Base(raw), ".json")
	}
	return raw
}

func harnessFromArm(arm string) string {
	s := strings.TrimPrefix(arm, "t12-")
	if idx := strings.LastIndex(s, "-r"); idx > 0 && isDigits(s[idx+2:]) {
		return s[:idx]
	}
	return s
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func Summarize(runs []RunRecord) Summary {
	return SummarizeK(runs, 0)
}

func SummarizeK(runs []RunRecord, k int) Summary {
	type key struct {
		task    string
		harness string
	}
	type bucket struct {
		runs   []RunRecord
		notRun int
	}
	buckets := map[key]*bucket{}
	var keys []key
	var allElapsed, allTokens []float64
	totalTrials, totalPassed, totalNotRun := 0, 0, 0

	for _, run := range runs {
		gk := key{task: run.Task, harness: run.Harness}
		b := buckets[gk]
		if b == nil {
			b = &bucket{}
			buckets[gk] = b
			keys = append(keys, gk)
		}
		if run.Status == "not-run" {
			b.notRun++
			totalNotRun++
			continue
		}
		b.runs = append(b.runs, run)
		totalTrials++
		if run.Passed {
			totalPassed++
		}
		if run.HasElapsed {
			allElapsed = append(allElapsed, run.ElapsedS)
		}
		if run.HasTokens {
			allTokens = append(allTokens, float64(run.Tokens))
		}
	}

	slices.SortFunc(keys, func(a, b key) int {
		if c := strings.Compare(a.task, b.task); c != 0 {
			return c
		}
		return strings.Compare(a.harness, b.harness)
	})

	groups := make([]GroupStats, 0, len(keys))
	activeGroups := 0
	sumPassAt1, sumPassAtK, sumPassPowK := 0.0, 0.0, 0.0
	maxK := k

	for _, gk := range keys {
		b := buckets[gk]
		gs := GroupStats{
			Task:    gk.task,
			Harness: gk.harness,
			Trials:  len(b.runs),
			NotRun:  b.notRun,
		}
		var elapsedVals, tokenVals []float64
		for _, r := range b.runs {
			if r.Passed {
				gs.Passed++
			}
			if r.HasElapsed {
				elapsedVals = append(elapsedVals, r.ElapsedS)
			}
			if r.HasTokens {
				tokenVals = append(tokenVals, float64(r.Tokens))
			}
		}
		gs.Elapsed = Spread(elapsedVals)
		gs.Tokens = Spread(tokenVals)
		if gs.Trials > 0 {
			groupK := k
			if groupK <= 0 {
				groupK = gs.Trials
			}
			gs.K = groupK
			if groupK > maxK {
				maxK = groupK
			}
			gs.PassAt1 = PassAtK(gs.Trials, gs.Passed, 1)
			gs.PassAtK = PassAtK(gs.Trials, gs.Passed, groupK)
			gs.PassPowK = PassPowK(gs.Trials, gs.Passed, groupK)
			activeGroups++
			sumPassAt1 += gs.PassAt1
			sumPassAtK += gs.PassAtK
			sumPassPowK += gs.PassPowK
		}
		groups = append(groups, gs)
	}

	if maxK <= 0 {
		maxK = 1
	}
	overall := GroupStats{
		Task:    "overall",
		Harness: "all",
		Trials:  totalTrials,
		Passed:  totalPassed,
		NotRun:  totalNotRun,
		K:       maxK,
		Elapsed: Spread(allElapsed),
		Tokens:  Spread(allTokens),
	}
	if activeGroups > 0 {
		overall.PassAt1 = sumPassAt1 / float64(activeGroups)
		overall.PassAtK = sumPassAtK / float64(activeGroups)
		overall.PassPowK = sumPassPowK / float64(activeGroups)
	}
	return Summary{K: maxK, Overall: overall, Groups: groups}
}

func FormatSummary(s Summary) string {
	if s.Overall.Trials == 0 && s.Overall.NotRun == 0 {
		return "bench summary: no trials\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "bench summary (k=%d)\n", s.K)
	fmt.Fprintf(&b, "%-24s %-8s %7s %8s %8s %8s %20s %22s\n",
		"task", "harness", "passed", "pass@1", fmt.Sprintf("pass@%d", s.K), fmt.Sprintf("pass^%d", s.K),
		"elapsed(med/iqr)", "tokens(med/iqr)")
	writeRow := func(g GroupStats) {
		fmt.Fprintf(&b, "%-24s %-8s %3d/%-3d %8.3f %8.3f %8.3f %20s %22s\n",
			g.Task, g.Harness, g.Passed, g.Trials,
			g.PassAt1, g.PassAtK, g.PassPowK,
			formatDurationSpread(g.Elapsed), formatIntSpread(g.Tokens))
	}
	for _, g := range s.Groups {
		writeRow(g)
	}
	if len(s.Groups) > 1 || s.Overall.Trials > 0 {
		writeRow(s.Overall)
	}
	if s.Overall.NotRun > 0 {
		fmt.Fprintf(&b, "not-run: %d\n", s.Overall.NotRun)
	}
	return b.String()
}

func formatDurationSpread(m MetricSpread) string {
	if m.Count == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1fs (IQR %.1fs)", m.Median, m.IQR)
}

func formatIntSpread(m MetricSpread) string {
	if m.Count == 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f (IQR %.0f)", m.Median, m.IQR)
}
