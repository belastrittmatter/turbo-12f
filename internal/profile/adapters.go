package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/globs"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

// The keys below belong to the host-side adapters: the profile checks their shape, the
// adapters (internal/adapters, cmd/t12-job, cmd/t12-queue) act on them. All are profile only.
var (
	deliveryAdapters = []string{"github", "gitlab", "bitbucket"}
	skillKeys        = []string{"repo", "rev", "path", "include", "wrap", "roles", "when", "sha256"}
	jobKeys          = []string{"name", "command", "adapter", "timeout_s", "config", "label"}
	skillRepoRe      = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	skillRevRe       = regexp.MustCompile(`^[0-9a-f]{40}$`)
	skillSHARe       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	jobNameRe        = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
)

// Intake names the issue tracker whose labelled issues become task files. For
// `asana-tasks` the scope is Project and Tag; for every other adapter Repo and Label.
type Intake struct {
	Adapter string `json:"adapter"`
	Repo    string `json:"repo,omitempty"`
	Label   string `json:"label,omitempty"`
	Project string `json:"project,omitempty"`
	Tag     string `json:"tag,omitempty"`
}

// Delivery names the forge the runner opens the change request on once a run is local-verified.
type Delivery struct {
	Adapter string `json:"adapter"`
}

// When limits a skill to repos that show a dependency or a tracked file.
type When struct {
	Dependency string
	Files      []string
}

func (w When) MarshalJSON() ([]byte, error) {
	if w.Dependency != "" {
		return json.Marshal(map[string]string{"dependency": w.Dependency})
	}
	return json.Marshal(map[string][]string{"files": w.Files})
}

// Skill pins one third-party skill: the repo and commit it comes from, the files kept, the
// roles that read it and the hash of the synced tree. The core only checks the shape and
// picks a role's pins; it never fetches anything.
type Skill struct {
	Repo    string   `json:"repo"`
	Rev     string   `json:"rev"`
	Path    string   `json:"path"`
	Include []string `json:"include"`
	Wrap    bool     `json:"wrap"`
	Roles   []string `json:"roles"`
	When    *When    `json:"when"`
	SHA256  string   `json:"sha256"`
}

// SkillRef is the part of a pin a step records: which skill, at which commit, with which hash.
type SkillRef struct {
	Name   string `json:"name"`
	Rev    string `json:"rev"`
	SHA256 string `json:"sha256"`
}

func asObject(raw json.RawMessage) (map[string]any, bool) {
	var v any
	if err := store.Decode(raw, &v); err != nil {
		return nil, false
	}
	obj, ok := v.(map[string]any)
	return obj, ok
}

// parseAdapterKeys reads intake, skills, delivery and jobs; roles are the profile's own.
func (p *Profile) parseAdapterKeys(raw map[string]json.RawMessage) error {
	if v, ok := raw["intake"]; ok {
		intake, err := parseIntake(v)
		if err != nil {
			return err
		}
		p.Intake = &intake
	}
	if v, ok := raw["skills"]; ok {
		skills, err := parseSkills(v, p.Roles)
		if err != nil {
			return err
		}
		p.Skills = skills
	}
	if v, ok := raw["delivery"]; ok {
		delivery, err := parseDelivery(v)
		if err != nil {
			return err
		}
		p.Delivery = &delivery
	}
	if v, ok := raw["jobs"]; ok {
		jobs, err := parseJobs(v)
		if err != nil {
			return err
		}
		p.Jobs = jobs
	}
	return nil
}

func nonBlank(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && strings.TrimSpace(s) != ""
}

func parseIntake(raw json.RawMessage) (Intake, error) {
	where := Path + ": intake"
	obj, ok := asObject(raw)
	if ok && obj["adapter"] == "asana-tasks" {
		for key := range obj {
			if key != "adapter" && key != "project" && key != "tag" {
				return Intake{}, fmt.Errorf("%s must be an object of adapter, project and tag", where)
			}
		}
		project, okProject := nonBlank(obj["project"])
		if !okProject {
			return Intake{}, fmt.Errorf("%s: project must be a non-empty string", where)
		}
		tag, okTag := nonBlank(obj["tag"])
		if !okTag {
			return Intake{}, fmt.Errorf("%s: tag must be a non-empty string", where)
		}
		return Intake{Adapter: "asana-tasks", Project: project, Tag: tag}, nil
	}
	if !ok {
		return Intake{}, fmt.Errorf("%s must be an object of adapter, repo and label", where)
	}
	for key := range obj {
		if key != "adapter" && key != "repo" && key != "label" {
			return Intake{}, fmt.Errorf("%s must be an object of adapter, repo and label", where)
		}
	}
	adapter, okAdapter := obj["adapter"].(string)
	if !okAdapter || !nameRe.MatchString(adapter) {
		return Intake{}, fmt.Errorf("%s: adapter must be a name matching %s", where, nameRe)
	}
	repo, okRepo := obj["repo"].(string)
	if !okRepo || !validOwnerName(repo) {
		return Intake{}, fmt.Errorf("%s: repo must look like owner/name", where)
	}
	out := Intake{Adapter: adapter, Repo: repo}
	if label, present := obj["label"]; present && label != nil {
		s, ok := nonBlank(label)
		if !ok {
			return Intake{}, fmt.Errorf("%s: label must be a non-empty string", where)
		}
		out.Label = s
	}
	return out, nil
}

// validOwnerName is `[^\s/]+(/[^\s/]+)+`: two or more parts with no space.
func validOwnerName(s string) bool {
	parts := strings.Split(s, "/")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		if part == "" || strings.IndexFunc(part, unicode.IsSpace) >= 0 {
			return false
		}
	}
	return true
}

func skillPath(v any) bool {
	s, ok := v.(string)
	return ok && s != "" && !strings.HasPrefix(s, "/") && !slices.Contains(strings.Split(s, "/"), "..") &&
		!strings.Contains(s, `\`)
}

func skillWhen(where string, v any) (*When, error) {
	if v == nil {
		return nil, nil
	}
	obj, ok := v.(map[string]any)
	if !ok || len(obj) != 1 {
		return nil, fmt.Errorf(`%s: when must be null, {"dependency": name} or {"files": [globs]}`, where)
	}
	if dep, ok := obj["dependency"]; ok {
		name, isString := dep.(string)
		if !isString || name == "" {
			return nil, fmt.Errorf("%s: when.dependency must be a package name", where)
		}
		return &When{Dependency: name}, nil
	}
	files, ok := obj["files"]
	if !ok {
		return nil, fmt.Errorf(`%s: when must be null, {"dependency": name} or {"files": [globs]}`, where)
	}
	list := stringList(files)
	if list == nil || len(list) == 0 || slices.Contains(list, "") {
		return nil, fmt.Errorf("%s: when.files must be a non-empty list of globs", where)
	}
	return &When{Files: list}, nil
}

// stringList is v as a list of strings, nil when it is not one (an empty list is non-nil).
func stringList(v any) []string {
	items, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil
		}
		out = append(out, s)
	}
	return out
}

func parseSkills(raw json.RawMessage, roles map[string]Role) (map[string]Skill, error) {
	pins, ok := asObject(raw)
	if !ok {
		return nil, fmt.Errorf("%s: skills must be an object of skill name to pin", Path)
	}
	names := make([]string, 0, len(pins))
	for name := range pins {
		names = append(names, name)
	}
	slices.Sort(names)
	roleNames := make([]string, 0, len(roles))
	for name := range roles {
		roleNames = append(roleNames, name)
	}
	slices.Sort(roleNames)
	out := make(map[string]Skill, len(pins))
	for _, name := range names {
		where := fmt.Sprintf("%s: skill %q", Path, name)
		if !nameRe.MatchString(name) {
			return nil, fmt.Errorf("%s: a skill name must match %s", where, nameRe)
		}
		pin, ok := pins[name].(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s must be an object of %v", where, sortedCopy(skillKeys))
		}
		for key := range pin {
			if !slices.Contains(skillKeys, key) {
				return nil, fmt.Errorf("%s must be an object of %v", where, sortedCopy(skillKeys))
			}
		}
		repo, ok := pin["repo"].(string)
		if !ok || !skillRepoRe.MatchString(repo) {
			return nil, fmt.Errorf("%s: repo must look like owner/name", where)
		}
		rev, ok := pin["rev"].(string)
		if !ok || !skillRevRe.MatchString(rev) {
			return nil, fmt.Errorf("%s: rev must be a 40-hex commit sha", where)
		}
		if !skillPath(pin["path"]) {
			return nil, fmt.Errorf("%s: path must be a relative path inside the repo, without '..': %v", where, pin["path"])
		}
		wrap := false
		if v, present := pin["wrap"]; present {
			if wrap, ok = v.(bool); !ok {
				return nil, fmt.Errorf("%s: wrap must be true or false", where)
			}
		}
		include := []string{}
		if v, present := pin["include"]; present {
			list := stringList(v)
			bad := list == nil
			for _, g := range list {
				bad = bad || !skillPath(g)
			}
			if bad || (!wrap && len(list) == 0) {
				return nil, fmt.Errorf("%s: include must be a list of relative globs, non-empty unless the skill is wrapped", where)
			}
			include = list
		} else if !wrap {
			return nil, fmt.Errorf("%s: include must be a list of relative globs, non-empty unless the skill is wrapped", where)
		}
		if wrap && len(include) > 0 {
			return nil, fmt.Errorf("%s: a wrapped skill is one file; it takes no include", where)
		}
		forRoles := stringList(pin["roles"])
		if len(forRoles) == 0 {
			return nil, fmt.Errorf("%s: roles must be a non-empty list of this run's roles %v", where, roleNames)
		}
		for _, r := range forRoles {
			if _, known := roles[r]; !known {
				return nil, fmt.Errorf("%s: roles must be a non-empty list of this run's roles %v", where, roleNames)
			}
		}
		sha, ok := pin["sha256"].(string)
		if !ok || !skillSHARe.MatchString(sha) {
			return nil, fmt.Errorf("%s: sha256 must be the 64-hex hash of the synced tree; run t12-adapter skills sync --update-hashes", where)
		}
		when, err := skillWhen(where, pin["when"])
		if err != nil {
			return nil, err
		}
		out[name] = Skill{Repo: repo, Rev: rev, Path: pin["path"].(string), Include: include, Wrap: wrap,
			Roles: dedupe(forRoles), When: when, SHA256: sha}
	}
	return out, nil
}

func sortedCopy(s []string) []string {
	c := slices.Clone(s)
	slices.Sort(c)
	return c
}

func dedupe(s []string) []string {
	out := make([]string, 0, len(s))
	for _, v := range s {
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func parseDelivery(raw json.RawMessage) (Delivery, error) {
	where := Path + ": delivery"
	obj, ok := asObject(raw)
	if _, hasAdapter := obj["adapter"]; !ok || len(obj) != 1 || !hasAdapter {
		return Delivery{}, fmt.Errorf("%s must be an object with only an adapter", where)
	}
	adapter, _ := obj["adapter"].(string)
	if !slices.Contains(deliveryAdapters, adapter) {
		return Delivery{}, fmt.Errorf("%s: adapter must be one of %v", where, deliveryAdapters)
	}
	return Delivery{Adapter: adapter}, nil
}

func parseJobs(raw json.RawMessage) ([]map[string]any, error) {
	var items []any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&items); err != nil || items == nil {
		return nil, fmt.Errorf("%s: jobs must be a list", Path)
	}
	jobs := make([]map[string]any, 0, len(items))
	for _, item := range items {
		job, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("%s: job %v must be an object", Path, item)
		}
		name, ok := job["name"].(string)
		if !ok || !jobNameRe.MatchString(name) {
			return nil, fmt.Errorf("%s: job name %v must match %s", Path, job["name"], jobNameRe)
		}
		jobs = append(jobs, job)
	}
	for _, job := range jobs {
		if err := checkJob(job); err != nil {
			return nil, err
		}
	}
	seen := map[string]bool{}
	for _, job := range jobs {
		name := job["name"].(string)
		if seen[name] {
			return nil, fmt.Errorf("%s: job name %q is used twice", Path, name)
		}
		seen[name] = true
	}
	return jobs, nil
}

func checkJob(job map[string]any) error {
	where := fmt.Sprintf("%s: job %q", Path, job["name"])
	var unknown []string
	for key := range job {
		if !slices.Contains(jobKeys, key) {
			unknown = append(unknown, key)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return fmt.Errorf("%s has unknown keys %v", where, unknown)
	}
	if label, ok := job["label"]; ok {
		if _, good := nonBlank(label); !good {
			return fmt.Errorf("%s: label must be a non-empty string", where)
		}
	}
	_, hasCommand := job["command"]
	_, hasAdapter := job["adapter"]
	_, hasTimeout := job["timeout_s"]
	_, hasConfig := job["config"]
	switch {
	case hasCommand && hasAdapter:
		return fmt.Errorf("%s has both command and adapter; a job is one or the other", where)
	case !hasCommand && !hasAdapter:
		return fmt.Errorf("%s has neither command nor adapter; a job is one or the other", where)
	case hasAdapter && hasTimeout:
		return fmt.Errorf("%s is an adapter job and cannot set timeout_s", where)
	case hasCommand && hasConfig:
		return fmt.Errorf("%s is a command job and cannot set config", where)
	}
	if !hasCommand {
		return nil
	}
	var argv []string
	switch command := job["command"].(type) {
	case string:
		argv = strings.Fields(command)
		if len(argv) == 0 {
			return fmt.Errorf("%s: command must not be empty", where)
		}
		if err := sandbox.CheckCommand(argv); err != nil {
			return fmt.Errorf("%s: %v", where, err)
		}
		return fmt.Errorf("%s: command must be a list, not a string", where)
	case []any:
		if len(command) == 0 {
			return fmt.Errorf("%s: command must not be empty", where)
		}
		for _, item := range command {
			s, ok := item.(string)
			if !ok {
				return fmt.Errorf("%s: command items must be strings", where)
			}
			argv = append(argv, s)
		}
		if slices.Contains(argv, "") {
			return fmt.Errorf("%s: command items must not be empty", where)
		}
		if err := sandbox.CheckCommand(argv); err != nil {
			return fmt.Errorf("%s: %v", where, err)
		}
		return nil
	}
	return fmt.Errorf("%s: command must be a string or a list", where)
}

// Source is the repo as it is at one commit: git only, no network.
type Source interface {
	// FileAt is the file's bytes at the commit, nil when the commit lacks it.
	FileAt(commit, path string) ([]byte, error)
	// Paths are every tracked path at the commit.
	Paths(commit string) ([]string, error)
}

type gitSource struct{ dir string }

// GitSource reads the git repo at dir.
func GitSource(dir string) Source { return gitSource{dir} }

func (g gitSource) FileAt(commit, path string) ([]byte, error) {
	return gitio.Exec.FileAt(g.dir, commit, path)
}

func (g gitSource) Paths(commit string) ([]string, error) {
	blobs, err := gitio.Tree{Dir: g.dir}.BlobMap(commit, func(string) bool { return true })
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(blobs))
	for path := range blobs {
		paths = append(paths, path)
	}
	return paths, nil
}

// ApplicableSkills are the pins `role` gets on this run, by name. A pin's `when` is read
// from the repo at `commit` (package.json dependencies, tracked files): git only, no network.
func (p Profile) ApplicableSkills(role string, src Source, commit string) ([]SkillRef, error) {
	var names []string
	for name, pin := range p.Skills {
		if slices.Contains(pin.Roles, role) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var manifest map[string]bool
	var paths []string
	pathsRead := false
	chosen := []SkillRef{}
	for _, name := range names {
		pin := p.Skills[name]
		switch {
		case pin.When != nil && pin.When.Dependency != "":
			if manifest == nil {
				var err error
				if manifest, err = dependencies(src, commit); err != nil {
					return nil, err
				}
			}
			if !manifest[pin.When.Dependency] {
				continue
			}
		case pin.When != nil:
			if !pathsRead {
				var err error
				if paths, err = src.Paths(commit); err != nil {
					return nil, err
				}
				pathsRead = true
			}
			if !slices.ContainsFunc(paths, func(path string) bool { return globs.Match(path, pin.When.Files) }) {
				continue
			}
		}
		chosen = append(chosen, SkillRef{Name: name, Rev: pin.Rev, SHA256: pin.SHA256})
	}
	return chosen, nil
}

func dependencies(src Source, commit string) (map[string]bool, error) {
	text, err := src.FileAt(commit, "package.json")
	if err != nil {
		return nil, err
	}
	manifest := map[string]bool{}
	if text == nil {
		return manifest, nil
	}
	at := commit
	if len(at) > 12 {
		at = at[:12]
	}
	var data any
	if !json.Valid(text) || store.Decode(text, &data) != nil {
		return nil, fmt.Errorf("package.json at %s is not valid JSON", at)
	}
	obj, ok := data.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("package.json at %s must be a JSON object", at)
	}
	for _, table := range []string{"dependencies", "devDependencies"} {
		if deps, ok := obj[table].(map[string]any); ok {
			for name := range deps {
				manifest[name] = true
			}
		}
	}
	return manifest, nil
}
