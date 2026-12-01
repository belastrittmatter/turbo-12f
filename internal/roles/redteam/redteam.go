package redteam

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/served"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	GitleaksImage = "ghcr.io/gitleaks/gitleaks@sha256:c00b6bd0aeb3071cbcb79009cb16a60dd9e0a7c60e2be9ab65d25e6bc8abbb7f"  // v8.30.1
	OSVImage      = "ghcr.io/google/osv-scanner@sha256:a70ffffc2bfd33482953e5d6b64c6fcdb30239717a07b0f0d3ab2859ce3e4cde" // v2.7.1
)

const GitleaksConfig = `[extend]
useDefault = true

[[rules]]
id = "generic-api-key"
[[rules.allowlists]]
description = "test fixtures: a value in a test file is not a credential by entropy alone"
paths = ['''(^|/)(tests?|e2e|__tests__|fixtures?)/''', '''\.(test|spec)\.[cm]?[jt]sx?$''']
[[rules.allowlists]]
description = "key names: lower-case words joined by dots (a storage or config key such as app.settings.v1), not a credential"
regexTarget = "secret"
regexes = ['''^[a-z][a-z0-9_-]*(\.[a-z0-9_-]+)+$''']
`

func DefaultOSVCache() string {
	home, homeErr := os.UserHomeDir()
	if v := strings.TrimSpace(os.Getenv("T12_OSV_CACHE")); v != "" {
		if homeErr == nil {
			if v == "~" {
				v = home
			} else if rest, ok := strings.CutPrefix(v, "~/"); ok {
				v = filepath.Join(home, rest)
			}
		}
		if abs, err := filepath.Abs(v); err == nil {
			return abs
		}
		return v
	}
	var unified string
	if root, err := record.DefaultRoot(); err == nil {
		unified = filepath.Join(root, "cache", "osv")
		if _, err := os.Stat(filepath.Join(unified, "osv-scalibr", "npm", "all.zip")); err == nil {
			return unified
		}
	}
	if homeErr == nil {
		homeUnified := filepath.Join(home, "t12", "cache", "osv")
		if homeUnified != unified {
			if _, err := os.Stat(filepath.Join(homeUnified, "osv-scalibr", "npm", "all.zip")); err == nil {
				return homeUnified
			}
		}
		legacy := filepath.Join(home, ".cache", "t12", "osv")
		if _, err := os.Stat(filepath.Join(legacy, "osv-scalibr", "npm", "all.zip")); err == nil {
			return legacy
		}
		if unified != "" {
			return unified
		}
		return legacy
	}
	return unified
}

type Input struct {
	Home           record.Home
	Request, Lane  string
	Worktree, Base string
	OSVCache       string
	Serve          []string
	ServeURL       string
	Image          string
	Exec           func(runner.Spec) (runner.Observation, error)
	Agent          *readonlysession.Options
	RiskTags       []string
	Criteria       []string
	TestCommands   [][]string
	CageExec       func(script string) (string, error)
	SquashHistory  bool
	SkipScanners   bool
}

type Result struct {
	Verdict      record.Verdict
	Findings     []record.Finding
	Report       record.Ref
	Squashed     string
	SquashedFrom string
}

func Run(in Input) (Result, error) {
	started := time.Now()
	commit, err := gitio.Run(in.Worktree, "rev-parse", "HEAD")
	if err != nil {
		return Result{}, err
	}
	rep := record.RoleReport{Role: "red-team", Request: in.Request, Lane: in.Lane, Step: "red-team", Started: started,
		NotDone: []string{"Semgrep CE on changed lines, ZAP passive and nuclei -dast (they need rule packs the Operator fetches at setup).",
			"ZAP active, the release's 30-minute full verification and the weekly osv rescan (D16)."},
		Next: "Code review"}
	var findings []record.Finding
	var failed []string
	var evidence strings.Builder
	var squashedFrom string

	if in.SkipScanners {
		evidence.WriteString("== scanners skipped (SkipScanners)\n")
		rep.NotDone = append(rep.NotDone, "gitleaks and osv-scanner: skipped (SkipScanners).")
	} else {
		leaks, out, err := gitleaks(in, commit)
		fmt.Fprintf(&evidence, "== gitleaks %s..%s\n%s\n", in.Base, commit, out)
		if err == nil && len(leaks) > 0 && in.SquashHistory {
			var squash string
			var n int
			var rescan []record.Finding
			if squash, n, rescan, out, err = squashLane(in, commit); squash != "" {
				fmt.Fprintf(&evidence, "== gitleaks %s..%s (the lane's %d commits squashed)\n%s\n", in.Base, squash, n, out)
			}
			if err == nil && squash != "" && len(rescan) == 0 {
				if err := (gitio.Tree{Dir: in.Worktree}).MoveBranchTo(squash); err != nil {
					return Result{}, err
				}
				rep.Did = append(rep.Did, fmt.Sprintf("gitleaks found %d secret(s) only in the lane's history, not in its tree: squashed the lane's %d commits %.12s..%.12s into %.12s with the same tree and moved the lane branch to it.",
					len(leaks), n, in.Base, commit, squash))
				squashedFrom, commit, leaks = commit, squash, nil
			}
			if err == nil && squash != "" && len(rescan) > 0 {
				leaks = rescan
			}
		}
		switch {
		case err != nil:
			failed = append(failed, "gitleaks: "+err.Error())
		default:
			findings = append(findings, leaks...)
			rep.Did = append(rep.Did, fmt.Sprintf("Ran gitleaks v8.30.1 (pinned) over %.12s..%.12s with no network: %d secret(s).", in.Base, commit, len(leaks)))
		}

		vulns, already, out, err := osv(in, commit)
		fmt.Fprintf(&evidence, "== osv-scanner\n%s\n", out)
		switch {
		case err != nil:
			failed = append(failed, "osv-scanner: "+err.Error())
		default:
			findings = append(findings, vulns...)
			rep.Did = append(rep.Did, fmt.Sprintf("Ran osv-scanner v2.7.1 (pinned) offline on package-lock.json: %d advisory(ies) on packages this lane adds or changes, %d already on the base.", len(vulns), already))
		}
	}

	if len(in.Serve) == 0 {
		rep.NotDone = append(rep.NotDone, "The origin check: the project has no serve command.")
	} else {
		origin, out, probe, err := originCheck(in, commit)
		fmt.Fprintf(&evidence, "== origin check\n%s\n", out)
		switch {
		case err != nil:
			failed = append(failed, "origin check: "+err.Error())
		case probe.sent > 0 && probe.reached == 0:
			rep.NotDone = append(rep.NotDone, fmt.Sprintf("The origin check: none of the %d write routes it found answered (404 or 405), so it proves nothing about them.", probe.sent))
		default:
			findings = append(findings, origin...)
			rep.Did = append(rep.Did, fmt.Sprintf("Served %.12s fresh in its cage and sent each of %d write routes a request from another site and one from the site itself: %d reached, %d without an Origin check.",
				commit, probe.sent, probe.reached, len(origin)))
		}
	}

	att, err := attack(in, commit)
	if err == nil && att.Ran && !att.Accepted && att.Status == omprpc.StatusCostCap {
		// A check that ran out of budget found nothing yet: blocking the conversation on it costs a person a retry
		// for what a second, larger session usually finishes.
		more := in.Agent.WithDefaults()
		more.MaxCostUSD *= 2
		more.MaxTokens *= 2
		again := in
		again.Agent = &more
		first := att.Cost
		rep.Did = append(rep.Did, fmt.Sprintf("The visitor-side check ran out of its $%.2f budget without an answer; ran it once more with $%.2f.",
			more.MaxCostUSD/2, more.MaxCostUSD))
		att, err = attack(again, commit)
		att.Cost.Tokens += first.Tokens
		att.Cost.USD += first.USD
		att.Cost.Seconds += first.Seconds
	}
	if att.Evidence != "" {
		fmt.Fprintf(&evidence, "== visitor-side check replay\n%s\n", att.Evidence)
	}
	switch {
	case err != nil:
		failed = append(failed, "visitor-side check: "+err.Error())
	case att.Ran && !att.Accepted:
		rep.Cost, rep.Context = att.Cost, att.Context
		rep.Did = append(rep.Did, fmt.Sprintf("Started the visitor-side verification on %s; the session ended %s without an answer.", strings.Join(att.Tags, ", "), att.Status))
		failed = append(failed, fmt.Sprintf("visitor-side check: the session ended %s without an answer: %s", att.Status, tailText(att.Detail, 300)))
	case att.Ran:
		findings = append(findings, att.Findings...)
		rep.Cost, rep.Context = att.Cost, att.Context
		rep.Did = append(rep.Did, fmt.Sprintf("Ran the visitor-side verification on %s for at most %s: %d finding(s), %d replayed on a fresh app; %d check(s) held.",
			strings.Join(att.Tags, ", "), AttackerTimeout, len(att.Findings), countSeverity(att.Findings, record.Blocking), len(att.Checked)))
		if len(att.Checked) > 0 {
			fmt.Fprintf(&evidence, "== visitor-side checks that held\n%s\n", strings.Join(att.Checked, "\n"))
		}
	case len(att.Tags) > 0:
		rep.NotDone = append(rep.NotDone, "The visitor-side verification on "+strings.Join(att.Tags, ", ")+": no agent or no serve command.")
	}

	ev, err := in.Home.Evidence(in.Request, in.Lane, "red-team", fmt.Sprintf("red-team-%.12s.txt", commit), []byte(evidence.String()))
	if err != nil {
		return Result{}, err
	}
	rep.Evidence, rep.Findings, rep.Ended = []record.Ref{ev}, findings, time.Now()
	if len(att.Proofs) > 0 {
		ref, err := served.KeepProofs(in.Home, in.Request, in.Lane, "red-team", commit, att.Proofs)
		if err != nil {
			return Result{}, err
		}
		rep.Evidence = append(rep.Evidence, ref)
	}
	res := Result{Verdict: record.Pass, Findings: findings}
	if squashedFrom != "" {
		res.Squashed, res.SquashedFrom = commit, squashedFrom
	}
	switch {
	case len(failed) > 0:
		res.Verdict = record.Blocked
		rep.Did = append(rep.Did, fmt.Sprintf("Ran the Red team scans on %.12s; %d of them wrote no report.", commit, len(failed)))
		rep.NotDone = append(rep.NotDone, failed...)
		rep.Next = "Fix the scanner setup (a missing report is never 'no findings'), then run again."
		res.Findings = append(res.Findings, record.Finding{ID: "red-team-scanner", Severity: record.Blocking, Rule: "red-team-scanner",
			Message: "a Red team scanner wrote no report: " + strings.Join(failed, "; ")})
	case slices.ContainsFunc(findings, func(f record.Finding) bool { return f.Severity == record.Blocking }):
		res.Verdict = record.Fail
		rep.Next = "The Engineer fixes what the confirmed findings show, then the checks run again."
	default:
		if in.SkipScanners {
			rep.Done = append(rep.Done, "Visitor-side security checks passed (offline scanners skipped)")
		} else {
			rep.Done = append(rep.Done, "No secret in the commit range")
		}
	}
	rep.Verdict = res.Verdict
	res.Report, err = in.Home.WriteReport(rep)
	return res, err
}

func squashLane(in Input, head string) (string, int, []record.Finding, string, error) {
	count, err := gitio.Run(in.Worktree, "rev-list", "--count", in.Base+".."+head)
	if err != nil {
		return "", 0, nil, "", err
	}
	n, err := strconv.Atoi(count)
	if err != nil || n < 2 {
		return "", n, nil, "", err
	}
	if _, err := gitio.Run(in.Worktree, "merge-base", "--is-ancestor", in.Base, head); err != nil {
		return "", n, nil, "", nil
	}
	subject, err := gitio.Run(in.Worktree, "log", "-1", "--format=%s", head)
	if err != nil {
		return "", n, nil, "", err
	}
	squash, err := gitio.Tree{Dir: in.Worktree}.Squash(in.Base, head, fmt.Sprintf("%s\n\nRequest %s, lane %s: the lane's %d commits squashed into one; gitleaks flagged a secret only in their history.",
		subject, in.Request, in.Lane, n))
	if err != nil {
		return "", n, nil, "", err
	}
	leaks, out, err := gitleaks(in, squash)
	return squash, n, leaks, out, err
}

func countSeverity(fs []record.Finding, severity string) int {
	n := 0
	for _, f := range fs {
		if f.Severity == severity {
			n++
		}
	}
	return n
}

// The stdout report is returned with the error: osv-scanner exits 1 when it finds advisories.
func docker(image, entrypoint string, mounts []string, env map[string]string, args ...string) (string, error) {
	argv := []string{"run", "--rm", "--network", "none", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--user", sandbox.ContainerUser(), "--entrypoint", entrypoint}
	for _, m := range mounts {
		argv = append(argv, "-v", m)
	}
	for k, v := range env {
		argv = append(argv, "-e", k+"="+v)
	}
	argv = append(append(argv, image), args...)
	cmd := exec.Command("docker", argv...)
	cmd.Env = sandbox.DockerClientEnv(os.Environ())
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if err != nil {
		return stdout.String(), fmt.Errorf("%v: %s", err, tailText(stderr.String(), 400))
	}
	return stdout.String(), nil
}

// The source is a directory holding only a `.git` file that points at the lane's git dir, so gitleaks reads the history but none of the
// lane's files: a lane `.gitleaks.toml` or `.gitleaksignore` (read from the source whatever --gitleaks-ignore-path says) cannot hide a secret.
func gitleaks(in Input, commit string) ([]record.Finding, string, error) {
	common, err := gitio.Run(in.Worktree, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, "", err
	}
	gitDir, err := gitio.Run(in.Worktree, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil, "", err
	}
	tmp, err := sandbox.MountScratch(in.Home.Dir, "gitleaks-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(tmp)
	config, source := filepath.Join(tmp, "gitleaks.toml"), filepath.Join(tmp, "source")
	if err := os.WriteFile(config, []byte(GitleaksConfig), 0o644); err != nil {
		return nil, "", err
	}
	if err := os.Mkdir(source, 0o755); err != nil {
		return nil, "", err
	}
	if err := os.WriteFile(filepath.Join(source, ".git"), []byte("gitdir: "+gitDir+"\n"), 0o644); err != nil {
		return nil, "", err
	}
	out, err := docker(GitleaksImage, "gitleaks", []string{common + ":" + common + ":ro", tmp + ":" + tmp + ":ro"}, nil,
		"git", "--log-opts="+in.Base+".."+commit, "--report-format", "json", "--report-path", "-", "--no-banner",
		"--redact", "--exit-code", "0", "--log-level", "error", "--config", config, source)
	if err != nil {
		return nil, out, err
	}
	var leaks []struct {
		RuleID, File, Commit string
		StartLine            int
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &leaks); err != nil {
		return nil, out, fmt.Errorf("gitleaks wrote no JSON report: %v", err)
	}
	var fs []record.Finding
	for _, l := range leaks {
		fs = append(fs, record.Finding{ID: "red-team-secret-" + store.SHA256([]byte(l.RuleID + l.File + l.Commit))[:8], Severity: record.Blocking,
			Rule: "secret", Path: l.File, Line: l.StartLine,
			Message: fmt.Sprintf("gitleaks finds a %s secret at %s:%d in commit %.12s (replay: `git show %.12s:%s`); remove it and rotate it", l.RuleID, l.File, l.StartLine, l.Commit, l.Commit, l.File)})
	}
	return fs, out, nil
}

type osvReport struct {
	Results []struct {
		Packages []struct {
			Package struct {
				Name, Version string
			} `json:"package"`
			Vulnerabilities []struct {
				ID      string `json:"id"`
				Summary string `json:"summary"`
			} `json:"vulnerabilities"`
		} `json:"packages"`
	} `json:"results"`
}

func osv(in Input, commit string) ([]record.Finding, int, string, error) {
	lock, err := gitio.Exec.FileAt(in.Worktree, commit, "package-lock.json")
	if err != nil || lock == nil {
		return nil, 0, "no package-lock.json", nil
	}
	// With no database osv-scanner --offline reports nothing at all, which would read as "no advisories".
	if _, err := os.Stat(filepath.Join(in.OSVCache, "osv-scalibr", "npm", "all.zip")); in.OSVCache == "" || err != nil {
		return nil, 0, "", fmt.Errorf("no offline npm database in %q: run the setup that downloads it", in.OSVCache)
	}
	out, err := docker(OSVImage, "/osv-scanner", []string{in.Worktree + ":" + in.Worktree + ":ro", in.OSVCache + ":/osv:ro"},
		map[string]string{"OSV_SCANNER_LOCAL_DB_CACHE_DIRECTORY": "/osv"},
		"scan", "source", "--offline", "--format", "json", "-L", in.Worktree+"/package-lock.json")
	var rep osvReport
	if jerr := json.Unmarshal([]byte(out), &rep); jerr != nil {
		if err == nil {
			err = jerr
		}
		return nil, 0, out, fmt.Errorf("osv-scanner wrote no JSON report: %v", err)
	}
	baseLock, _ := gitio.Exec.FileAt(in.Worktree, in.Base, "package-lock.json")
	var base struct {
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	_ = json.Unmarshal(baseLock, &base)
	onBase := map[string]bool{}
	for key, pkg := range base.Packages {
		if _, after, ok := strings.CutLast(key, "node_modules/"); ok {
			onBase[after+"@"+pkg.Version] = true
		}
	}
	var fs []record.Finding
	already := 0
	for _, r := range rep.Results {
		for _, p := range r.Packages {
			for _, v := range p.Vulnerabilities {
				if onBase[p.Package.Name+"@"+p.Package.Version] {
					already++
					continue
				}
				fs = append(fs, record.Finding{ID: "red-team-osv-" + store.SHA256([]byte(v.ID + p.Package.Name + p.Package.Version))[:8],
					Severity: record.ShouldFix, Rule: "advisory", Path: "package-lock.json",
					Message: fmt.Sprintf("%s@%s has the advisory %s: %s (no replay, so it does not block)", p.Package.Name, p.Package.Version, v.ID, v.Summary)})
			}
		}
	}
	return fs, already, out, nil
}

const (
	routeMethod = `(get|post|put|patch|delete|del)`
	quotedName  = `(?:'[^']*'|"[^"]*"|` + "`[^`]*`" + `)`
	quotedPath  = `(?:'(/[^']*)'|"(/[^"]*)"|` + "`(/[^`]*)`" + `)`
)

var (
	routerRouteRe    = regexp.MustCompile(`\.` + routeMethod + `\(\s*` + quotedPath)
	effectEndpointRe = regexp.MustCompile(`\bHttpApiEndpoint\.` + routeMethod + `\(\s*` + quotedName + `(?:\s*,\s*` + quotedPath + `|\s*\)\s*` + "`(/[^`]*)`" + `)`)
	routeParamRe     = regexp.MustCompile(`:[A-Za-z_]\w*`)
	// mountRe finds a router mounted under a path: Hono's app.route('/api/tasks', tasks), Express's app.use('/api', api).
	mountRe = regexp.MustCompile(`([A-Za-z_$][\w$]*)\s*\.\s*(?:route|use)\(\s*` + quotedPath + `\s*,\s*([A-Za-z_$][\w$]*)\s*[,)]`)
	// basePathRe finds a Hono app created with a base path: const api = new Hono().basePath('/api').
	basePathRe = regexp.MustCompile(`([A-Za-z_$][\w$]*)\s*=\s*new\s+Hono\b[^;\n]*?\.basePath\(\s*` + quotedPath)
)

type route struct {
	method string
	path   string
}

func normalizeRoutePath(raw string) (string, bool) {
	var b strings.Builder
	for i := 0; i < len(raw); {
		if i+1 < len(raw) && raw[i] == '$' && raw[i+1] == '{' {
			depth := 1
			j := i + 2
			for j < len(raw) && depth > 0 {
				switch raw[j] {
				case '{':
					depth++
				case '}':
					depth--
				}
				j++
			}
			if depth != 0 {
				return "", false
			}
			b.WriteByte('1')
			i = j
			continue
		}
		b.WriteByte(raw[i])
		i++
	}
	p := routeParamRe.ReplaceAllString(b.String(), "1")
	if !strings.HasPrefix(p, "/") || strings.ContainsAny(p, " \t\r\n'\"$`\\") {
		return "", false
	}
	return p, true
}

func collectRouteMatches(re *regexp.Regexp, src string, out []route) []route {
	for _, m := range re.FindAllStringSubmatch(src, -1) {
		method := strings.ToUpper(m[1])
		if method == "DEL" {
			method = "DELETE"
		}
		var rawPath string
		for _, g := range m[2:] {
			if g != "" {
				rawPath = g
				break
			}
		}
		if p, ok := normalizeRoutePath(rawPath); ok {
			out = append(out, route{method: method, path: p})
		}
	}
	return out
}

// mounts are the path prefixes routers are mounted under, by the router's variable name. Names are matched across
// files: a router exported as tasksRoutes is mounted under that name where it is imported.
type mounts struct {
	under map[string][]string // router -> parent router, mount path pairs flattened as "parent\x00path"
	base  map[string]string
}

func firstPath(groups []string) string {
	for _, g := range groups {
		if g != "" {
			return g
		}
	}
	return ""
}

func (m *mounts) read(src string) {
	for _, g := range mountRe.FindAllStringSubmatch(src, -1) {
		parent, child := g[1], g[len(g)-1]
		m.under[child] = append(m.under[child], parent+"\x00"+firstPath(g[2:len(g)-1]))
	}
	for _, g := range basePathRe.FindAllStringSubmatch(src, -1) {
		m.base[g[1]] = firstPath(g[2:])
	}
}

// prefix is the path a router's routes are served under.
func (m *mounts) prefix(router string, depth int) string {
	own := m.base[router]
	if depth > 8 || len(m.under[router]) == 0 {
		return own
	}
	parent, at, _ := strings.Cut(m.under[router][0], "\x00")
	return joinPath(joinPath(m.prefix(parent, depth+1), at), own)
}

func joinPath(prefix, p string) string {
	prefix = strings.TrimRight(prefix, "/")
	switch {
	case prefix == "":
		return p
	case p == "" || p == "/":
		return prefix
	}
	return prefix + p
}

// receiverBefore is the variable a method call at src[dot] is made on, following a chain back to its head:
// tasks.post('/').patch('/:id') gives tasks for both calls.
func receiverBefore(src string, dot int) string {
	for range 32 {
		j := dot - 1
		for j >= 0 && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
			j--
		}
		if j < 0 {
			return ""
		}
		if src[j] != ')' {
			end := j + 1
			for j >= 0 && (src[j] == '_' || src[j] == '$' || src[j] >= 'a' && src[j] <= 'z' || src[j] >= 'A' && src[j] <= 'Z' || src[j] >= '0' && src[j] <= '9') {
				j--
			}
			return src[j+1 : end]
		}
		depth := 0
		for ; j >= 0; j-- {
			if src[j] == ')' {
				depth++
			} else if src[j] == '(' {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		j--
		for j >= 0 && (src[j] == '_' || src[j] == '$' || src[j] >= 'a' && src[j] <= 'z' || src[j] >= 'A' && src[j] <= 'Z' || src[j] >= '0' && src[j] <= '9') {
			j--
		}
		if j < 0 || src[j] != '.' {
			return ""
		}
		dot = j
	}
	return ""
}

func extractRoutes(src string, m *mounts) []route {
	var rs []route
	for _, idx := range routerRouteRe.FindAllStringSubmatchIndex(src, -1) {
		method := strings.ToUpper(src[idx[2]:idx[3]])
		if method == "DEL" {
			method = "DELETE"
		}
		var rawPath string
		for g := 4; g+1 < len(idx); g += 2 {
			if idx[g] >= 0 {
				rawPath = src[idx[g]:idx[g+1]]
				break
			}
		}
		if p, ok := normalizeRoutePath(joinPath(m.prefix(receiverBefore(src, idx[0]), 0), rawPath)); ok {
			rs = append(rs, route{method: method, path: p})
		}
	}
	return collectRouteMatches(effectEndpointRe, src, rs)
}

func routes(in Input, commit string) ([]route, error) {
	listing, err := gitio.Run(in.Worktree, "ls-tree", "-r", "-z", "--name-only", commit, "--", "src")
	if err != nil {
		return nil, err
	}
	var sources []string
	m := &mounts{under: map[string][]string{}, base: map[string]string{}}
	for p := range strings.SplitSeq(listing, "\x00") {
		if p == "" {
			continue
		}
		src, _ := gitio.Exec.FileAt(in.Worktree, commit, p)
		sources = append(sources, string(src))
		m.read(string(src))
	}
	var rs []route
	for _, src := range sources {
		for _, r := range extractRoutes(src, m) {
			if !slices.Contains(rs, r) {
				rs = append(rs, r)
			}
		}
	}
	return rs, nil
}

func (in Input) app() served.App {
	return served.App{Home: in.Home, Worktree: in.Worktree, Serve: in.Serve, URL: in.ServeURL, Image: in.Image, Exec: in.Exec}
}

func freshApp(in Input, script string) (runner.Observation, error) {
	return in.app().Fresh("red-team-"+in.Request+"-"+in.Lane, script)
}

// originProbe counts the write routes the origin check sent requests to and those that answered (not 404 or 405).
type originProbe struct{ sent, reached int }

const foreignOrigin = "https://other-site.example"

// originCheck sends each write route one request from another site and one from the site itself. A route that
// answers both the same way never looked at the Origin header, which code review refuses (sec-origin), so the
// finding blocks here, where it is cheaper to fix. A route that refuses both (401, 403) cannot be told apart and is
// left to code review.
func originCheck(in Input, commit string) ([]record.Finding, string, originProbe, error) {
	rs, err := routes(in, commit)
	if err != nil {
		return nil, "", originProbe{}, err
	}
	self := in.ServeURL
	if u, err := url.Parse(in.ServeURL); err == nil && u.Host != "" {
		self = u.Scheme + "://" + u.Host
	}
	var probes strings.Builder
	var probe originProbe
	curl := func(method, path, origin string) string {
		return fmt.Sprintf(`"$(curl -s -o /dev/null -w '%%{http_code}|%%{redirect_url}' -X %s -H 'Origin: %s' -H 'Content-Type: application/json' --data '{}' '%s%s')"`,
			method, origin, in.ServeURL, path)
	}
	for _, r := range rs {
		if r.method == "GET" {
			continue
		}
		probe.sent++
		fmt.Fprintf(&probes, "echo '%s %s '%s' '%s\n", r.method, r.path, curl(r.method, r.path, foreignOrigin), curl(r.method, r.path, self))
	}
	if probes.Len() == 0 {
		return nil, "no write route in src", probe, nil
	}
	obs, err := freshApp(in, probes.String())
	out := obs.Stdout + obs.Stderr
	if err != nil {
		return nil, out, probe, err
	}
	var fs []record.Finding
	for line := range strings.SplitSeq(strings.TrimSpace(obs.Stdout), "\n") {
		parts := strings.Fields(line)
		if len(parts) < 4 {
			continue
		}
		method, path := parts[0], parts[1]
		fcode, fredirect, _ := strings.Cut(parts[2], "|")
		scode, _, _ := strings.Cut(parts[3], "|")
		foreign, _ := strconv.Atoi(fcode)
		same, _ := strconv.Atoi(scode)
		unreached := func(c int) bool { return c == 0 || c == 404 || c == 405 }
		if unreached(foreign) && unreached(same) {
			continue
		}
		probe.reached++
		recipe := fmt.Sprintf("curl -X %s -H 'Origin: %s' -H 'Content-Type: application/json' --data '{}' %s%s", method, foreignOrigin, in.ServeURL, path)
		id := store.SHA256([]byte(method + path))[:8]
		switch {
		case foreign >= 200 && foreign < 300:
			fs = append(fs, record.Finding{ID: "red-team-origin-" + id, Severity: record.Blocking, Rule: "origin",
				Message: fmt.Sprintf("%s %s accepts a write from another site (HTTP %d on a fresh app), so a page on any site can change data here. Check the request's Origin against the site's own origin and answer 403 when it differs (code review rule sec-origin). Replay: `%s`.", method, path, foreign, recipe)})
		case foreign >= 300 && foreign < 400:
			if l := strings.ToLower(fredirect); !strings.Contains(l, "sign") && !strings.Contains(l, "login") {
				fs = append(fs, record.Finding{ID: "red-team-origin-redirect-" + id, Severity: record.ShouldFix, Rule: "origin-redirect",
					Message: fmt.Sprintf("%s %s answers a write from another site with a redirect to %q (HTTP %d); it may have written. Replay: `%s`.", method, path, fredirect, foreign, recipe)})
			}
		case foreign == same && foreign != 401 && foreign != 403:
			fs = append(fs, record.Finding{ID: "red-team-origin-unchecked-" + id, Severity: record.Blocking, Rule: "origin",
				Message: fmt.Sprintf("%s %s answers a write from another site exactly as one from the site itself (HTTP %d both), so it never checks the Origin header. Check the request's Origin against the site's own origin and answer 403 when it differs (code review rule sec-origin). Replay: `%s`.", method, path, foreign, recipe)})
		}
	}
	return fs, out, probe, nil
}

func tailText(s string, n int) string {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}
