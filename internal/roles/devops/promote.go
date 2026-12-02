package devops

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// UnmarshalJSON reads an artifact.json written before the project rename, whose key was `product`.
func (a *Artifact) UnmarshalJSON(data []byte) error {
	type plain Artifact
	legacy := struct {
		*plain
		Product string `json:"product"`
	}{plain: (*plain)(a)}
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	if a.Project == "" {
		a.Project = legacy.Product
	}
	return nil
}

type Artifact struct {
	Project string  `json:"project"`
	Tree    string  `json:"tree"`
	Commit  string  `json:"commit"`
	Request string  `json:"request"`
	At      float64 `json:"at"`
	Dir     string  `json:"-"`
}

// ArtifactKind is the documents kind of a kept artifact (key "<project>/<tree>"). The record is in the database;
// the built files (dist/) are a cache of the tree under the state home's scratch, built by the deploy dry-run on
// the host that ran it. A host that does not have them cannot deploy the artifact until the tree is built there.
const ArtifactKind = "artifact"

// PromotionsStream is the log stream of a project's promotions.
func promotionsStream(project string) string { return "promotions:" + project }

func artifactKey(project, tree string) string { return project + "/" + tree }

func distDir(home record.Home, project, tree string) string {
	return filepath.Join(home.Dir, "artifacts", project, tree, "dist")
}

// KeepArtifact keeps the artifact of a tree: its record in the database and a copy of the built files. A tree that
// already has an artifact keeps it.
func KeepArtifact(home record.Home, a Artifact, built string) (Artifact, error) {
	if existing, err := LoadArtifact(home, a.Project, a.Tree); err == nil {
		if existing.Dir == "" {
			if err := cacheDist(home, a.Project, a.Tree, built); err != nil {
				return a, err
			}
			existing.Dir = distDir(home, a.Project, a.Tree)
		}
		return existing, nil
	} else if !errors.Is(err, db.ErrNotFound) {
		return a, err
	}
	if err := cacheDist(home, a.Project, a.Tree, built); err != nil {
		return a, err
	}
	_, err := home.DB.PutDoc(context.Background(), ArtifactKind, artifactKey(a.Project, a.Tree), a, db.Absent)
	if errors.Is(err, db.ErrRevMismatch) {
		return LoadArtifact(home, a.Project, a.Tree)
	}
	if err != nil {
		return a, err
	}
	a.Dir = distDir(home, a.Project, a.Tree)
	return a, nil
}

// cacheDist copies the built files into the tree's cache folder (atomically: a half copy is never visible).
func cacheDist(home record.Home, project, tree, built string) error {
	dist := distDir(home, project, tree)
	if _, err := os.Stat(dist); err == nil {
		return nil
	}
	parent := filepath.Dir(dist)
	if err := os.MkdirAll(filepath.Dir(parent), 0o755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(filepath.Dir(parent), tree+".tmp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.Chmod(tmp, 0o755); err != nil {
		return err
	}
	if err := copyArtifact(built, filepath.Join(tmp, "dist")); err != nil {
		return err
	}
	if err := os.Rename(tmp, parent); err != nil {
		if _, serr := os.Stat(dist); serr == nil {
			return nil
		}
		return err
	}
	return nil
}

// LoadArtifact reads the kept artifact of a tree (db.ErrNotFound if there is none). Dir is its built files, ""
// when this host does not have them.
func LoadArtifact(home record.Home, project, tree string) (Artifact, error) {
	doc, err := home.DB.GetDoc(context.Background(), ArtifactKind, artifactKey(project, tree))
	if err != nil {
		return Artifact{}, err
	}
	var a Artifact
	if err := doc.Decode(&a); err != nil {
		return Artifact{}, fmt.Errorf("the artifact of %s is unreadable: %w", artifactKey(project, tree), err)
	}
	if dist := distDir(home, project, tree); dirExists(dist) {
		a.Dir = dist
	}
	return a, nil
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

// Artifacts lists every kept artifact of a project, in no particular order.
func Artifacts(home record.Home, project string) ([]Artifact, error) {
	docs, err := home.DB.ListDocs(context.Background(), ArtifactKind, project+"/")
	if err != nil {
		return nil, err
	}
	out := make([]Artifact, 0, len(docs))
	for _, d := range docs {
		var a Artifact
		if err := d.Decode(&a); err != nil {
			return nil, fmt.Errorf("the artifact of %s is unreadable: %w", d.Key, err)
		}
		out = append(out, a)
	}
	return out, nil
}

func copyArtifact(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a regular file; an artifact holds files only", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
}

type Deployer interface {
	Name() string
	Deploy(env string, a Artifact) (output string, err error)
	Healthy(env string) error
}

type DryRunOnly struct{}

func (DryRunOnly) Name() string { return "dry-run only (no account, H10)" }
func (DryRunOnly) Deploy(string, Artifact) (string, error) {
	return "not uploaded: no cloud account on this host", nil
}
func (DryRunOnly) Healthy(string) error { return nil }

type FailureClass string

const (
	Transient  FailureClass = "transient"
	Credential FailureClass = "credential"
	Incident   FailureClass = "incident"
)

var (
	credentialRe = regexp.MustCompile(`(?i)\b(401|403)\b|authentication error|invalid (api )?token|unauthorized|forbidden|not authorized`)
	transientRe  = regexp.MustCompile(`(?i)\b5\d\d\b|ECONNRESET|ETIMEDOUT|ENOTFOUND|EAI_AGAIN|network|timed? ?out|connection (reset|refused)|temporarily unavailable`)
)

func Classify(output string) FailureClass {
	switch {
	case credentialRe.MatchString(output):
		return Credential
	case transientRe.MatchString(output):
		return Transient
	}
	return Incident
}

type Promotion struct {
	Tree     string `json:"tree"`
	Commit   string `json:"commit"`
	Deployer string `json:"deployer"`
	Outcome  string `json:"outcome"`
	Class    string `json:"class,omitempty"`
	Previous string `json:"previous,omitempty"`
	Detail   string `json:"detail,omitempty"`
	// URL is where a real deploy went live (empty for a dry run).
	URL string  `json:"url,omitempty"`
	At  float64 `json:"at"`
}

func Promotions(home record.Home, project string) ([]Promotion, error) {
	lines, err := home.DB.ReadLog(context.Background(), promotionsStream(project), 0, 0)
	if err != nil {
		return nil, err
	}
	var out []Promotion
	for _, l := range lines {
		var p Promotion
		if err := json.Unmarshal(l.Line, &p); err != nil {
			return nil, fmt.Errorf("promotion %d of %s is unreadable: %w", l.ID, project, err)
		}
		out = append(out, p)
	}
	return out, nil
}

func appendPromotion(home record.Home, project string, p Promotion) error {
	_, err := home.DB.AppendLog(context.Background(), promotionsStream(project), p)
	return err
}

type PromoteSpec struct {
	Request, Project, RepoDir string
	Ref                       string
	Deployer                  Deployer
	Retries                   int
	Wait                      time.Duration
}

type PromoteResult struct {
	Verdict   record.Verdict
	Promotion Promotion
	Report    record.Ref
}

func Promote(home record.Home, spec PromoteSpec) (PromoteResult, error) {
	if spec.Ref == "" {
		if prod, _, err := project.LoadRepo(spec.RepoDir); err == nil && prod.Branches.Main != "" {
			spec.Ref = prod.Branches.Main
		} else {
			spec.Ref = project.DefaultMainBranch
		}
	}
	if spec.Retries == 0 {
		spec.Retries = 3
	}
	if spec.Wait == 0 {
		spec.Wait = 5 * time.Second
	}
	if spec.Deployer == nil {
		spec.Deployer = DryRunOnly{}
	}
	started := time.Now()
	rep := record.RoleReport{Role: role, Request: spec.Request, Step: "promote", Started: started}
	res := PromoteResult{}
	finish := func(p Promotion, verdict record.Verdict, findings ...record.Finding) (PromoteResult, error) {
		p.Deployer, p.At = spec.Deployer.Name(), float64(time.Now().UnixMilli())/1000
		if err := appendPromotion(home, spec.Project, p); err != nil {
			return res, err
		}
		rep.Verdict, rep.Findings, rep.Ended = verdict, findings, time.Now()
		rep.Next = map[record.Verdict]string{record.Pass: "SRE watches production for its window", record.Fail: "The incident goes to the Strategist",
			record.Blocked: "An Operator fixes what is named, then promotes again"}[verdict]
		ref, err := home.WriteReport(rep)
		res.Verdict, res.Promotion, res.Report = verdict, p, ref
		return res, err
	}

	commit, err := gitio.Exec.RevParse(spec.RepoDir, spec.Ref)
	if err != nil {
		return res, fmt.Errorf("promote: %s in %s: %w", spec.Ref, spec.RepoDir, err)
	}
	tree, err := gitio.Exec.RevParse(spec.RepoDir, commit+"^{tree}")
	if err != nil {
		return res, err
	}
	p := Promotion{Tree: tree, Commit: commit}
	rep.Did = append(rep.Did, fmt.Sprintf("Read %s at %.12s: tree %.12s", spec.Ref, commit, tree))
	art, err := LoadArtifact(home, spec.Project, tree)
	switch {
	case errors.Is(err, db.ErrNotFound):
		p.Outcome, p.Detail = "refused", "no staging dry-run kept an artifact of this tree"
		return finish(p, record.Blocked, record.Finding{ID: "promote-untested-tree", Severity: record.Blocking, Rule: "promote.untested",
			Message: fmt.Sprintf("%s at %.12s has tree %.12s, and no staging dry-run kept an artifact of it: it is not deployed. Merge to %s only from staging, after its dry-run passed.", spec.Ref, commit, tree, spec.Ref)})
	case err != nil:
		return res, err
	case art.Dir == "":
		if _, dry := spec.Deployer.(DryRunOnly); dry {
			p.Outcome, p.Detail = "refused", NoAccountAdvice
			return finish(p, record.Blocked, record.Finding{ID: "promote-no-account", Severity: record.Blocking, Rule: "promote.no-account", Message: NoAccountAdvice})
		}
		p.Outcome, p.Detail = "refused", "the built files of this tree are not on this host"
		return finish(p, record.Blocked, record.Finding{ID: "promote-no-build", Severity: record.Blocking, Rule: "promote.no-build",
			Message: fmt.Sprintf("The artifact of tree %.12s is kept, but its built files are not on this host: run the staging dry-run for this tree here, then promote again.", tree)})
	}
	if pre, ok := spec.Deployer.(interface{ Preflight(Artifact) error }); ok {
		if err := pre.Preflight(art); err != nil {
			p.Outcome, p.Detail = "refused", err.Error()
			return finish(p, record.Blocked, record.Finding{ID: "promote-unservable", Severity: record.Blocking, Rule: "promote.unservable",
				Message: "Production is refused: " + err.Error()})
		}
	}
	rep.Did = append(rep.Did, fmt.Sprintf("Found the artifact staging built for this tree at %.12s (request %s)", art.Commit, art.Request))

	var previous *Promotion
	history, err := Promotions(home, spec.Project)
	if err != nil {
		return res, err
	}
	for i, live := range slices.Backward(history) {

		if live.Outcome != "promoted" && live.Outcome != "rolled-back" {
			continue
		}
		if live.Tree != tree {
			previous = &live
			break
		}
		for j := i; j >= 0; j-- {
			if history[j].Outcome == "promoted" && history[j].Tree == tree {
				if history[j].Previous != "" {
					previous = &Promotion{Tree: history[j].Previous}
				}
				break
			}
		}
		break
	}

	var out string
	for attempt := 0; ; attempt++ {
		out, err = spec.Deployer.Deploy("production", art)
		if err == nil {
			break
		}
		class := Classify(out + " " + err.Error())
		if class == Transient && attempt < spec.Retries {
			rep.Did = append(rep.Did, fmt.Sprintf("Deploy attempt %d failed on the network or the vendor; retrying (free)", attempt+1))
			time.Sleep(spec.Wait)
			continue
		}
		p.Outcome, p.Class, p.Detail = "failed", string(class), store.LastLine(out+" "+err.Error())
		if class == Credential {
			return finish(p, record.Blocked, record.Finding{ID: "promote-credential", Severity: record.Blocking, Rule: "promote.credential",
				Message: "The cloud vendor rejected the deploy token: an environment Problem for the Operators. " + p.Detail})
		}
		return finish(p, record.Fail, record.Finding{ID: "promote-incident", Severity: record.Blocking, Rule: "promote.incident",
			Message: "The production deploy failed: an incident. " + p.Detail})
	}
	rep.Did = append(rep.Did, fmt.Sprintf("Deployed with %s: %s", spec.Deployer.Name(), store.LastLine(out)))
	if u, ok := spec.Deployer.(interface{ URL() string }); ok {
		p.URL = u.URL()
	}
	if err := spec.Deployer.Healthy("production"); err != nil {
		p.Outcome, p.Class, p.Detail = "rolled-back", string(Incident), err.Error()
		if previous == nil {
			p.Outcome = "failed"
			return finish(p, record.Fail, record.Finding{ID: "promote-health", Severity: record.Blocking, Rule: "promote.health",
				Message: "Production failed its health check after the promotion, and there is no earlier version to roll back to: an incident. " + err.Error()})
		}
		prev, err2 := LoadArtifact(home, spec.Project, previous.Tree)
		if err2 == nil && prev.Dir == "" {
			err2 = errors.New("its built files are not on this host")
		}
		if err2 == nil {
			_, err2 = spec.Deployer.Deploy("production", prev)
		}
		if err2 != nil {
			p.Outcome = "failed"
			return finish(p, record.Fail, record.Finding{ID: "promote-rollback", Severity: record.Blocking, Rule: "promote.rollback",
				Message: fmt.Sprintf("Production failed its health check, and rolling the code back to %.12s failed too: %v", previous.Tree, err2)})
		}
		p.Tree, p.Commit, p.Previous = previous.Tree, prev.Commit, tree
		rep.Did = append(rep.Did, fmt.Sprintf("Rolled the code back to tree %.12s (data untouched)", previous.Tree))
		return finish(p, record.Fail, record.Finding{ID: "promote-health", Severity: record.Blocking, Rule: "promote.health",
			Message: fmt.Sprintf("Production failed its health check after the promotion; the code is back on tree %.12s and an incident opens. %s", previous.Tree, err)})
	}
	p.Outcome = "promoted"
	if previous != nil {
		p.Previous = previous.Tree
	}
	if p.URL != "" {
		rep.Done = append(rep.Done, fmt.Sprintf("Production runs tree %.12s at %s", tree, p.URL))
	} else {
		rep.Done = append(rep.Done, fmt.Sprintf("Production runs tree %.12s", tree))
	}
	return finish(p, record.Pass)
}

const RollBackWindow = 24 * time.Hour

func RollBack(home record.Home, project string, d Deployer, now time.Time) (Promotion, error) {
	history, err := Promotions(home, project)
	if err != nil {
		return Promotion{}, err
	}
	var latest *Promotion
	rolledBack := false
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Outcome == "promoted" {
			latest = &history[i]
			rolledBack = slices.ContainsFunc(history[i+1:], func(h Promotion) bool { return h.Outcome == "rolled-back" && h.Previous == latest.Tree })
			break
		}
	}
	switch {
	case latest == nil:
		return Promotion{}, errors.New("nothing was promoted, so there is nothing to roll back")
	case rolledBack:
		return Promotion{}, errors.New("the latest promotion was already rolled back: going further back needs a person")
	case latest.Previous == "":
		return Promotion{}, errors.New("the live version is the first one promoted: there is no earlier version to roll back to")
	case now.Sub(time.UnixMilli(int64(latest.At*1000))) > RollBackWindow:
		return Promotion{}, fmt.Errorf("the live version was promoted more than %s ago: a person decides a rollback that late", RollBackWindow)
	}
	prev, err := LoadArtifact(home, project, latest.Previous)
	if err != nil {
		return Promotion{}, err
	}
	if prev.Dir == "" {
		return Promotion{}, fmt.Errorf("the built files of tree %.12s are not on this host: run its staging dry-run here first", latest.Previous)
	}
	if _, err := d.Deploy("production", prev); err != nil {
		return Promotion{}, fmt.Errorf("rolling back to %.12s failed: %w", latest.Previous, err)
	}
	p := Promotion{Tree: latest.Previous, Commit: prev.Commit, Deployer: d.Name(), Outcome: "rolled-back", Previous: latest.Tree,
		Detail: "rolled back by SRE after an alert", At: float64(now.UnixMilli()) / 1000}
	return p, appendPromotion(home, project, p)
}
