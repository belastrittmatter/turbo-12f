package profile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/globs"
)

// projectNameRe is what a project may be called: it is also the `<name>` of an Asana
// `project:<name>` tag, which Asana matches without regard to case, so it is lower case.
var projectNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

var projectKeys = []string{"paths", "tiers", "static", "test_build_command", "test_report",
	"assertion_pattern", "failure_count_pattern", "not_red_pattern", "build_timeout_s", "qc_timeout_s", "engineer"}

var movedKeys = projectKeys[1 : len(projectKeys)-1]

type Project struct {
	Paths               []string         `json:"paths"`
	Tiers               map[string]Tier  `json:"tiers,omitempty"`
	Static              []map[string]any `json:"static,omitempty"`
	TestBuildCommand    []string         `json:"test_build_command,omitempty"`
	TestReport          string           `json:"test_report"`
	AssertionPattern    string           `json:"assertion_pattern"`
	FailureCountPattern string           `json:"failure_count_pattern,omitempty"`
	NotRedPattern       string           `json:"not_red_pattern,omitempty"`
	BuildTimeoutS       int              `json:"build_timeout_s"`
	QCTimeoutS          int              `json:"qc_timeout_s"`
	Engineer            string           `json:"engineer,omitempty"`

	Present map[string]bool `json:"-"`
}

func projectFields(p *Project) []field {
	return []field{
		{"paths", "a list of relative globs", &p.Paths},
		{"tiers", "an object of tiers, each with a command and globs", &p.Tiers},
		{"static", "a list of static check objects", &p.Static},
		{"test_build_command", "a list of strings", &p.TestBuildCommand},
		{"test_report", "a string", &p.TestReport},
		{"assertion_pattern", "a string", &p.AssertionPattern},
		{"failure_count_pattern", "a string", &p.FailureCountPattern},
		{"not_red_pattern", "a string", &p.NotRedPattern},
		{"build_timeout_s", "an integer", &p.BuildTimeoutS},
		{"qc_timeout_s", "an integer", &p.QCTimeoutS},
		{"engineer", "a string", &p.Engineer},
	}
}

func parseProjects(raw map[string]json.RawMessage) (map[string]Project, error) {
	value, ok := raw["projects"]
	if !ok {
		return nil, nil
	}
	var moved []string
	for _, key := range movedKeys {
		if _, set := raw[key]; set {
			moved = append(moved, key)
		}
	}
	if len(moved) > 0 {
		return nil, fmt.Errorf("%s: %v belong inside a project when the profile declares projects", Path, moved)
	}
	var spec map[string]json.RawMessage
	if err := json.Unmarshal(value, &spec); err != nil || len(spec) == 0 {
		return nil, fmt.Errorf("%s: projects must be an object of project name to project with at least one project", Path)
	}
	out := make(map[string]Project, len(spec))
	for name, body := range spec {
		where := fmt.Sprintf("%s: projects.%s", Path, name)
		if !projectNameRe.MatchString(name) {
			return nil, fmt.Errorf("%s: a project name must match %s", where, projectNameRe)
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
			return nil, fmt.Errorf("%s must be an object of %s", where, strings.Join(projectKeys, ", "))
		}
		if _, old := obj["gates"]; old {
			return nil, fmt.Errorf("%s: %s", where, GatesRenamed)
		}
		var unknown []string
		for key := range obj {
			if !slices.Contains(projectKeys, key) {
				unknown = append(unknown, key)
			}
		}
		if len(unknown) > 0 {
			slices.Sort(unknown)
			return nil, fmt.Errorf("%s: unknown keys %v (a project holds %s)", where, unknown, strings.Join(projectKeys, ", "))
		}
		project := Project{
			TestReport: "text", AssertionPattern: DefaultAssertionPattern,
			BuildTimeoutS: DefaultBuildTimeoutS, QCTimeoutS: DefaultQCTimeoutS, Present: map[string]bool{},
		}
		for _, f := range projectFields(&project) {
			v, set := obj[f.key]
			if !set {
				continue
			}
			if err := checkShape(f.key, v); err != nil {
				return nil, fmt.Errorf("%s: %s must be %s", where, f.key, f.kind)
			}
			dec := json.NewDecoder(bytes.NewReader(v))
			dec.DisallowUnknownFields()
			dec.UseNumber()
			if err := dec.Decode(f.dst); err != nil {
				return nil, fmt.Errorf("%s: %s must be %s", where, f.key, f.kind)
			}
			project.Present[f.key] = true
		}
		if _, set := obj["paths"]; !set {
			return nil, fmt.Errorf("%s: paths is required: the globs of the files the project owns", where)
		}
		out[name] = project
	}
	return out, nil
}

func (p Profile) checkProjects() error {
	names := p.ProjectNames()
	for _, name := range names {
		pr := p.Projects[name]
		where := fmt.Sprintf("%s: projects.%s", Path, name)
		if err := checkGlobs(where+".paths", pr.Paths); err != nil {
			return err
		}
		if err := checkTiers(where, pr.Tiers); err != nil {
			return err
		}
		if pr.TestBuildCommand != nil {
			if err := checkArgv(where+".test_build_command", pr.TestBuildCommand); err != nil {
				return err
			}
		}
		if pr.BuildTimeoutS <= 0 || pr.QCTimeoutS <= 0 {
			return fmt.Errorf("%s: build_timeout_s and qc_timeout_s must be > 0", where)
		}
		if err := CheckEngineer(where, pr.Engineer); err != nil {
			return err
		}
		if !slices.Contains(testReports, pr.TestReport) {
			return fmt.Errorf("%s: test_report must be one of %v", where, testReports)
		}
		if err := CheckPatterns(where, pr.AssertionPattern, pr.FailureCountPattern, pr.NotRedPattern); err != nil {
			return err
		}
		for _, g := range pr.Static {
			if gate, _ := g["name"].(string); gate == "" {
				return fmt.Errorf("%s: every static check needs a non-empty string name", where)
			}
		}
	}
	for i, a := range names {
		for _, b := range names[i+1:] {
			if x, y, clash := pathsOverlap(p.Projects[a].Paths, p.Projects[b].Paths); clash {
				return fmt.Errorf("%s: projects %s and %s overlap: %q and %q", Path, a, b, x, y)
			}
		}
	}
	return nil
}

func (p Profile) ProjectNames() []string {
	names := make([]string, 0, len(p.Projects))
	for name := range p.Projects {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func globRoot(glob string) []string {
	var root []string
	for seg := range strings.SplitSeq(path.Clean(glob), "/") {
		if strings.ContainsAny(seg, "*?[") {
			break
		}
		root = append(root, seg)
	}
	return root
}

func pathsOverlap(a, b []string) (string, string, bool) {
	for _, x := range a {
		for _, y := range b {
			rx, ry := globRoot(x), globRoot(y)
			n := min(len(rx), len(ry))
			if slices.Equal(rx[:n], ry[:n]) {
				return x, y, true
			}
		}
	}
	return "", "", false
}

func inProject(paths []string, touch string) bool {
	return globs.Match(touch, paths) || globs.Match(strings.TrimSuffix(touch, "/")+"/x", paths)
}

func TaskProject(task map[string]any) (string, error) {
	v, ok := task["project"]
	if !ok {
		v, ok = task["product"]
	}
	if !ok || v == nil {
		return "", nil
	}
	name, ok := v.(string)
	if !ok || strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("task: project must be a non-empty string")
	}
	return name, nil
}

func (p Profile) ForTask(task map[string]any) (Profile, error) {
	name, err := TaskProject(task)
	if err != nil {
		return p, err
	}
	if len(p.Projects) == 0 {
		if name != "" {
			return p, fmt.Errorf("task names project %s, but %s declares no projects", name, Path)
		}
		return p, nil
	}
	declared := strings.Join(p.ProjectNames(), ", ")
	if name == "" {
		return p, fmt.Errorf("task names no project: set project to one of %s", declared)
	}
	pr, ok := p.Projects[name]
	if !ok {
		return p, fmt.Errorf("unknown project %s; %s declares %s", name, Path, declared)
	}
	if len(pr.Tiers) == 0 {
		return p, fmt.Errorf("project %s has no tiers yet", name)
	}
	if list, ok := task["touches"].([]any); ok {
		for _, t := range list {
			if touch, ok := t.(string); ok && !inProject(pr.Paths, path.Clean(touch)) {
				return p, fmt.Errorf("touches %q is outside the paths of project %s (%s)", touch, name, strings.Join(pr.Paths, ", "))
			}
		}
	}
	out := p
	out.Project, out.ProjectPaths = name, pr.Paths
	out.Tiers, out.Static, out.TestBuildCommand = pr.Tiers, pr.Static, pr.TestBuildCommand
	out.TestReport, out.AssertionPattern = pr.TestReport, pr.AssertionPattern
	out.FailureCountPattern, out.NotRedPattern = pr.FailureCountPattern, pr.NotRedPattern
	out.BuildTimeoutS, out.QCTimeoutS = pr.BuildTimeoutS, pr.QCTimeoutS
	out.Present = make(map[string]bool, len(p.Present)+len(pr.Present))
	maps.Copy(out.Present, p.Present)
	for _, key := range movedKeys {
		out.Present[key] = pr.Present[key]
	}
	if pr.Present["engineer"] {
		out.Engineer, out.Present["engineer"] = pr.Engineer, true
	}
	return out, nil
}
