package ui

import (
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
)

type projectPromotion struct {
	Tree     string `json:"tree"`
	Commit   string `json:"commit"`
	Deployer string `json:"deployer"`
	Outcome  string `json:"outcome"`
	Class    string `json:"class,omitempty"`
	Previous string `json:"previous,omitempty"`
	Detail   string `json:"detail,omitempty"`
	// URL is where a real deploy went live.
	URL string `json:"url,omitempty"`
	At  int64  `json:"at"`
}

type projectBuild struct {
	Tree    string `json:"tree"`
	Commit  string `json:"commit"`
	Request string `json:"request,omitempty"`
	At      int64  `json:"at"`
}

type projectDeploymentsPage struct {
	Project string `json:"project"`
	Target  string `json:"target"`
	// Connected says the viewer connected a hosting account, so their releases deploy for real.
	Connected  bool                 `json:"connected"`
	Preview    previewView          `json:"preview"`
	TrySite    *trySiteView         `json:"trySite,omitempty"`
	Live       *projectPromotion    `json:"live"`
	Promotions []projectPromotion   `json:"promotions"`
	Builds     []projectBuild       `json:"builds"`
	Releases   []projectDeliveryRow `json:"releases"`
}

func (s *Server) projectDeploymentsPage(w http.ResponseWriter, r *http.Request, v viewer) {
	pc, ok := s.projectContext(w, r, v)
	if !ok {
		return
	}
	history, err := devops.Promotions(s.Home, pc.name)
	if err != nil {
		s.fail(w, err)
		return
	}
	promotions := make([]projectPromotion, 0, len(history))
	for _, p := range history {
		promotions = append(promotions, projectPromotion{Tree: p.Tree, Commit: p.Commit, Deployer: p.Deployer, Outcome: p.Outcome,
			Class: p.Class, Previous: p.Previous, Detail: p.Detail, URL: p.URL, At: int64(p.At)})
	}
	var live *projectPromotion
	for i := len(promotions) - 1; i >= 0; i-- {
		cur := promotions[i]
		if cur.Outcome != "promoted" {
			continue
		}
		if slices.ContainsFunc(promotions[i+1:], func(p projectPromotion) bool { return p.Outcome == "rolled-back" && p.Previous == cur.Tree }) {
			continue
		}
		live = &cur
		break
	}
	slices.Reverse(promotions)

	cf, vc := s.hostingOf(v)
	writeJSON(w, http.StatusOK, projectDeploymentsPage{
		Project:    pc.name,
		Target:     devops.ProductionLineFor(cf, vc),
		Connected:  cf || vc,
		TrySite:    s.trySiteOfProject(pc.name, false),
		Preview:    s.previewOfProject(pc.name),
		Live:       live,
		Promotions: promotions,
		Builds:     s.projectBuilds(pc.name),
		Releases:   s.projectDeliveredRows(pc.ids),
	})
}

// projectBuilds lists the deployables kept from a passing deploy dry-run: one per source tree.
func (s *Server) projectBuilds(name string) []projectBuild {
	out := []projectBuild{}
	artifacts, err := devops.Artifacts(s.Home, name)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: builds of %s: %v\n", name, err)
		return out
	}
	for _, a := range artifacts {
		if a.Tree == "" {
			continue
		}
		out = append(out, projectBuild{Tree: a.Tree, Commit: a.Commit, Request: a.Request, At: int64(a.At)})
	}
	slices.SortFunc(out, func(a, b projectBuild) int {
		if a.At != b.At {
			return int(b.At - a.At)
		}
		return strings.Compare(a.Tree, b.Tree)
	})
	return out
}
