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

// productNameRe is what a product may be called: it is also the `<name>` of an Asana
// `product:<name>` tag, which Asana matches without regard to case, so it is lower case.
var productNameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// productKeys are the keys a product holds: the settings of one product's tests. They are
// not accepted at the top level of a profile that declares products. Everything else stays
// repo-wide: reviews, protected and security paths, roles, intake, delivery, skills, jobs,
// budgets and max_lanes.
var productKeys = []string{"paths", "tiers", "static", "test_build_command", "test_report",
	"assertion_pattern", "failure_count_pattern", "not_red_pattern", "build_timeout_s", "qc_timeout_s", "engineer"}

// movedKeys are the top-level keys that a profile with products moves into each product. `engineer`
// is the exception: it may stay at the top as the default of every product, and a product's own wins.
var movedKeys = productKeys[1 : len(productKeys)-1]

// Product is one product of the repo: the paths it owns and how its tests run. A product
// with no tiers is declared and not started: no task may name it.
type Product struct {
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

	// Present names the keys the profile sets for this product.
	Present map[string]bool `json:"-"`
}

func productFields(p *Product) []field {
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

// parseProducts reads the `products` object. The top-level test keys must be absent: a
// profile either declares products or sets one product's keys at the top, never both.
func parseProducts(raw map[string]json.RawMessage) (map[string]Product, error) {
	value, ok := raw["products"]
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
		return nil, fmt.Errorf("%s: %v belong inside a product when the profile declares products", Path, moved)
	}
	var spec map[string]json.RawMessage
	if err := json.Unmarshal(value, &spec); err != nil || len(spec) == 0 {
		return nil, fmt.Errorf("%s: products must be an object of product name to product with at least one product", Path)
	}
	out := make(map[string]Product, len(spec))
	for name, body := range spec {
		where := fmt.Sprintf("%s: products.%s", Path, name)
		if !productNameRe.MatchString(name) {
			return nil, fmt.Errorf("%s: a product name must match %s", where, productNameRe)
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(body, &obj); err != nil || obj == nil {
			return nil, fmt.Errorf("%s must be an object of %s", where, strings.Join(productKeys, ", "))
		}
		if _, old := obj["gates"]; old {
			return nil, fmt.Errorf("%s: %s", where, GatesRenamed)
		}
		var unknown []string
		for key := range obj {
			if !slices.Contains(productKeys, key) {
				unknown = append(unknown, key)
			}
		}
		if len(unknown) > 0 {
			slices.Sort(unknown)
			return nil, fmt.Errorf("%s: unknown keys %v (a product holds %s)", where, unknown, strings.Join(productKeys, ", "))
		}
		product := Product{
			TestReport: "text", AssertionPattern: DefaultAssertionPattern,
			BuildTimeoutS: DefaultBuildTimeoutS, QCTimeoutS: DefaultQCTimeoutS, Present: map[string]bool{},
		}
		for _, f := range productFields(&product) {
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
			product.Present[f.key] = true
		}
		if _, set := obj["paths"]; !set {
			return nil, fmt.Errorf("%s: paths is required: the globs of the files the product owns", where)
		}
		out[name] = product
	}
	return out, nil
}

func (p Profile) checkProducts() error {
	names := p.ProductNames()
	for _, name := range names {
		pr := p.Products[name]
		where := fmt.Sprintf("%s: products.%s", Path, name)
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
			if x, y, clash := pathsOverlap(p.Products[a].Paths, p.Products[b].Paths); clash {
				return fmt.Errorf("%s: products %s and %s overlap: %q and %q", Path, a, b, x, y)
			}
		}
	}
	return nil
}

// ProductNames are the declared products, sorted.
func (p Profile) ProductNames() []string {
	names := make([]string, 0, len(p.Products))
	for name := range p.Products {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// globRoot is the literal directory part of a glob: its segments up to the first one that
// holds a wildcard. `factory/**` is `factory`; `**/*.ts` is the empty root.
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

// pathsOverlap says two lists of globs can match the same file, judged by their literal
// directory parts: one is the same as, or inside, the other. It errs on the side of saying
// yes, so a profile never ends up with two products that own one file.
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

// inProduct says a task's touches root lies inside the product's paths: the path itself, or
// a file below it, matches one of them.
func inProduct(paths []string, touch string) bool {
	return globs.Match(touch, paths) || globs.Match(strings.TrimSuffix(touch, "/")+"/x", paths)
}

// TaskProduct is the product a task names: "" when it names none.
func TaskProduct(task map[string]any) (string, error) {
	v, ok := task["product"]
	if !ok || v == nil {
		return "", nil
	}
	name, ok := v.(string)
	if !ok || strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("task: product must be a non-empty string")
	}
	return name, nil
}

// ForTask is the profile as the task's product sees it: the product's test settings in
// the places the rest of the core reads them, so Apply merges the task under them as it
// does for a profile without products. A profile that declares products refuses a task
// that names none, an unknown product, a product with no tiers yet, and `touches` outside
// the product's paths. A profile with none refuses a task that names a product.
func (p Profile) ForTask(task map[string]any) (Profile, error) {
	name, err := TaskProduct(task)
	if err != nil {
		return p, err
	}
	if len(p.Products) == 0 {
		if name != "" {
			return p, fmt.Errorf("task names product %s, but %s declares no products", name, Path)
		}
		return p, nil
	}
	declared := strings.Join(p.ProductNames(), ", ")
	if name == "" {
		return p, fmt.Errorf("task names no product: set product to one of %s", declared)
	}
	pr, ok := p.Products[name]
	if !ok {
		return p, fmt.Errorf("unknown product %s; %s declares %s", name, Path, declared)
	}
	if len(pr.Tiers) == 0 {
		return p, fmt.Errorf("product %s has no tiers yet", name)
	}
	if list, ok := task["touches"].([]any); ok {
		for _, t := range list {
			if touch, ok := t.(string); ok && !inProduct(pr.Paths, path.Clean(touch)) {
				return p, fmt.Errorf("touches %q is outside the paths of product %s (%s)", touch, name, strings.Join(pr.Paths, ", "))
			}
		}
	}
	out := p
	out.Product, out.ProductPaths = name, pr.Paths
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
