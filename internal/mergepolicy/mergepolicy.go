package mergepolicy

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
)

const (
	DataLoss      = "data-loss"
	Auth          = "auth"
	Licence       = "licence"
	Delivery      = "delivery"
	Review        = "review"
	DiffCapWaiver = "diff-cap-waiver"
)

const (
	ByAcceptor = "acceptor"
	ByOperator = "operator or listed approver"
)

const (
	EvApproval = "approval"
	EvMatch    = "policy-match"
)

var DefaultLicences = []string{"MIT", "ISC", "Apache-2.0", "BSD-2-Clause", "BSD-3-Clause", "0BSD", "BlueOak-1.0.0", "Unlicense", "CC0-1.0"}

var AuthGlobs = []string{"**/*auth*", "**/*session*", "**/*login*", "**/*passkey*", "**/*webauthn*", "**/*password*"}

type Input struct {
	Worktree, Base, Commit string
	Rules                  []string
	RiskTags               []string
	Licences               []string
	EveryPart              bool
}

type Match struct {
	Rule     string   `json:"rule"`
	Why      string   `json:"why"`
	Paths    []string `json:"paths,omitempty"`
	Approver string   `json:"approver"`
}

var destructive = regexp.MustCompile(`(?i)\b(drop\s+(table|column)|alter\s+table\s+\S+\s+(drop|rename)|rename\s+(column|to)|delete\s+from|truncate)\b`)

func Evaluate(in Input) ([]Match, error) {
	changed, err := gitio.Run(in.Worktree, "diff", "--name-only", "--no-renames", "-z", in.Base, in.Commit)
	if err != nil {
		return nil, err
	}
	paths := slices.DeleteFunc(strings.Split(changed, "\x00"), func(p string) bool { return p == "" })
	var out []Match
	for _, rule := range in.Rules {
		var m *Match
		switch rule {
		case DataLoss:
			m, err = dataLoss(in, paths)
		case Auth:
			m = auth(in, paths)
		case Licence:
			m, err = licence(in)
		case Delivery:
			m, err = delivery(in)
		default:
			err = fmt.Errorf("merge_policy: unknown rule %q", rule)
		}
		if err != nil {
			return nil, err
		}
		if m != nil {
			out = append(out, *m)
		}
	}
	if in.EveryPart {
		out = append(out, Match{Rule: Review, Approver: ByAcceptor, Why: "this project is set to review every part before it merges"})
	}
	return out, nil
}

func dataLoss(in Input, paths []string) (*Match, error) {
	var hits []string
	for _, p := range paths {
		if !globs.Match(p, []string{"migrations/**", "**/migrations/**"}) {
			continue
		}
		diff, err := gitio.Run(in.Worktree, "diff", "--no-color", "-U0", in.Base, in.Commit, "--", p)
		if err != nil {
			return nil, err
		}
		for line := range strings.SplitSeq(diff, "\n") {
			if strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "+++") && destructive.MatchString(line) {
				hits = append(hits, p)
				break
			}
		}
	}
	if len(hits) == 0 {
		return nil, nil
	}
	return &Match{Rule: DataLoss, Paths: hits, Approver: ByAcceptor,
		Why: "a migration drops or renames a table or column, or deletes rows: stored posts or accounts can be lost"}, nil
}

func auth(in Input, paths []string) *Match {
	var hits []string
	for _, p := range paths {
		if globs.Match(strings.ToLower(p), AuthGlobs) {
			hits = append(hits, p)
		}
	}
	if len(hits) == 0 && !slices.Contains(in.RiskTags, "auth") {
		return nil
	}
	why := "the change touches sign-in or session code"
	if len(hits) == 0 {
		why = "the plan marks the change as touching sign-in (risk tag auth)"
	}
	return &Match{Rule: Auth, Paths: hits, Approver: ByOperator, Why: why}
}

func licence(in Input) (*Match, error) {
	allow := in.Licences
	if allow == nil {
		allow = DefaultLicences
	}
	names := func(rev string) (map[string]bool, error) {
		raw, err := gitio.Exec.FileAt(in.Worktree, rev, "package.json")
		if err != nil || raw == nil {
			return map[string]bool{}, nil
		}
		var pkg struct{ Dependencies, DevDependencies map[string]string }
		if err := json.Unmarshal(raw, &pkg); err != nil {
			return nil, err
		}
		out := map[string]bool{}
		for n := range pkg.Dependencies {
			out[n] = true
		}
		for n := range pkg.DevDependencies {
			out[n] = true
		}
		return out, nil
	}
	before, err := names(in.Base)
	if err != nil {
		return nil, err
	}
	after, err := names(in.Commit)
	if err != nil {
		return nil, err
	}
	lockRaw, _ := gitio.Exec.FileAt(in.Worktree, in.Commit, "package-lock.json")
	var lock struct {
		Packages map[string]struct {
			License string `json:"license"`
		} `json:"packages"`
	}
	if lockRaw != nil {
		_ = json.Unmarshal(lockRaw, &lock)
	}
	var bad []string
	for name := range after {
		if before[name] {
			continue
		}
		if l := lock.Packages["node_modules/"+name].License; !slices.Contains(allow, l) {
			if l == "" {
				l = "no licence recorded"
			}
			bad = append(bad, fmt.Sprintf("%s (%s)", name, l))
		}
	}
	if len(bad) == 0 {
		return nil, nil
	}
	slices.Sort(bad)
	return &Match{Rule: Licence, Paths: []string{"package.json"}, Approver: ByOperator,
		Why: "a new dependency's licence is not on the allowlist: " + strings.Join(bad, ", ")}, nil
}

func delivery(in Input) (*Match, error) {
	fields := func(rev string) (map[string]any, error) {
		raw, err := gitio.Exec.FileAt(in.Worktree, rev, ".t12/config.json")
		if err == nil && raw == nil {
			raw, err = gitio.Exec.FileAt(in.Worktree, rev, ".t12/product.json")
		}
		if err != nil || raw == nil {
			return map[string]any{}, nil
		}
		var all map[string]any
		if err := json.Unmarshal(raw, &all); err != nil {
			return nil, err
		}
		out := map[string]any{}
		for _, k := range []string{"delivery", "watch", "credentials"} {
			out[k] = all[k]
		}
		return out, nil
	}
	before, err := fields(in.Base)
	if err != nil {
		return nil, err
	}
	after, err := fields(in.Commit)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(before)
	a, _ := json.Marshal(after)
	if string(a) == string(b) {
		return nil, nil
	}
	return &Match{Rule: Delivery, Paths: []string{".t12/config.json"}, Approver: ByOperator,
		Why: "the delivery, watch or credential-name fields of .t12/config.json change: where and how the project ships"}, nil
}

func PatchID(worktree, base, commit string) (string, error) {
	diff, err := gitio.Run(worktree, "diff", "--no-color", base, commit)
	if err != nil {
		return "", err
	}
	cmd := exec.Command("git", "patch-id", "--stable")
	cmd.Dir = worktree
	cmd.Stdin = strings.NewReader(diff + "\n")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git patch-id: %w", err)
	}
	id, _, _ := strings.Cut(strings.TrimSpace(string(out)), " ")
	return id, nil
}
