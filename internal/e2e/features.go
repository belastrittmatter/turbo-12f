package e2e

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

const (
	Root = "e2e"
	Dir  = Root + "/features"
)

func IsPath(p string) bool {
	return p == Root || strings.HasPrefix(p, Root+"/")
}

func FeaturePath(capability, scenarioID string) string {
	return path.Join(Dir, capability, scenarioID+".feature")
}

func Features(c spec.Change, ids []string) map[string]string {
	out := map[string]string{}
	for _, cp := range c.Capabilities {
		for _, r := range cp.Requirements {
			for _, s := range r.Scenarios {
				if ids != nil && !slices.Contains(ids, s.ID) {
					continue
				}
				out[FeaturePath(cp.Name, s.ID)] = render(cp, r, s)
			}
		}
	}
	return out
}

func render(cp spec.Capability, r spec.Requirement, s spec.Scenario) string {
	var b strings.Builder
	tags := "@" + r.ID + " @" + s.ID
	if s.ReadOnly {
		tags += " @readonly"
	}
	fmt.Fprintf(&b, "Feature: %s\n  %s\n\n  %s\n  Scenario: %s %s\n", cp.Name, oneLine(cp.Story), tags, s.ID, oneLine(s.Name))
	for _, part := range []struct {
		keyword string
		clauses []string
	}{{"Given", s.Given}, {"When", s.When}, {"Then", s.Then}} {
		for i, c := range part.clauses {
			kw := part.keyword
			if i > 0 {
				kw = "And"
			}
			fmt.Fprintf(&b, "    %s %s\n", kw, oneLine(c))
		}
	}
	return b.String()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
