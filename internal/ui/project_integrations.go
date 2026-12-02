package ui

import (
	"context"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/trysite"
)

type integrationVar struct {
	Name    string   `json:"name"`
	Set     []string `json:"set"`
	Missing []string `json:"missing"`
}

type integrationCallback struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type integrationView struct {
	Provider  string                `json:"provider"`
	Name      string                `json:"name"`
	Use       string                `json:"use"`
	Auth      string                `json:"auth"`
	Ready     bool                  `json:"ready"`
	Vars      []integrationVar      `json:"vars"`
	KeysURL   string                `json:"keysUrl,omitempty"`
	KeysHint  string                `json:"keysHint"`
	Path      string                `json:"path,omitempty"`
	Callbacks []integrationCallback `json:"callbacks"`
}

func envLink(project string) string { return "/p/" + url.PathEscape(project) + "/env" }

func (s *Server) siteOrigins(project string) (test, production string) {
	if cfg, err := trysite.ConfigFromEnv(os.Getenv); err == nil {
		if host := cfg.Host(project); host != "" {
			test = "https://" + host
		}
	}
	if test == "" {
		if st, err := trysite.Open(s.Home.DB).StatusOf(context.Background(), project); err == nil && st.State == trysite.Live {
			test = strings.TrimRight(st.URL, "/")
		}
	}
	if history, err := devops.Promotions(s.Home, project); err == nil {
		for _, p := range slices.Backward(history) {
			if p.Outcome == "promoted" && p.URL != "" {
				production = strings.TrimRight(p.URL, "/")
				break
			}
		}
	}
	return test, production
}

func (s *Server) integrationsOf(project string) []integrationView {
	declared, err := projectenv.Open(s.Home).Integrations(project)
	out := make([]integrationView, 0, len(declared))
	if err != nil || len(declared) == 0 {
		return out
	}
	test, production := s.siteOrigins(project)
	for _, d := range declared {
		v := integrationView{Provider: d.Provider, Name: d.Label(), Use: d.Use, Auth: string(d.Auth), Ready: d.Ready(),
			KeysURL: d.KeysURL(), KeysHint: d.KeysHint(), Path: d.Path(), Callbacks: []integrationCallback{}}
		for _, vs := range d.Vars {
			v.Vars = append(v.Vars, integrationVar{Name: vs.Name, Set: nonNil(vs.Set), Missing: nonNil(vs.MissingIn())})
		}
		if v.Path != "" {
			for _, site := range []struct{ label, origin string }{{"Test site", test}, {"Live site", production}} {
				if site.origin != "" {
					v.Callbacks = append(v.Callbacks, integrationCallback{Label: site.label, URL: site.origin + v.Path})
				}
			}
		}
		out = append(out, v)
	}
	return out
}

func (s *Server) keyNeeds(row requestRow) []InboxItem {
	if row.Project == "" {
		return nil
	}
	declared, err := projectenv.Open(s.Home).IntegrationsOf(row.Project, row.ID)
	if err != nil {
		return nil
	}
	var out []InboxItem
	for _, d := range declared {
		if !d.Ready() {
			out = append(out, InboxItem{Request: row.ID, Title: row.Title, What: "Add your " + d.Label() + " key", Kind: inboxKey, Vars: d.Missing(), Link: envLink(row.Project)})
		}
	}
	return out
}
