package projectenv

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/integrations"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// RuntimeEnvironments are where an integration's keys must be set: the test site reads Preview, the live site Production.
// Development is never one of them: the factory's own runs (building, testing) use fakes and never see a real key.
var RuntimeEnvironments = []string{Preview, Production}

type Declared struct {
	integrations.Integration
	Request string
	Vars    []VarStatus
}

type VarStatus struct {
	Name string
	// Set lists the environments that hold a value, in the order of Environments.
	Set []string
}

func (v VarStatus) MissingIn() []string {
	var out []string
	for _, e := range RuntimeEnvironments {
		if !slices.Contains(v.Set, e) {
			out = append(out, e)
		}
	}
	return out
}

func (d Declared) Ready() bool { return len(d.Missing()) == 0 }

func (d Declared) Missing() []string {
	var out []string
	for _, v := range d.Vars {
		if len(v.MissingIn()) > 0 {
			out = append(out, v.Name)
		}
	}
	return out
}

type declaredRow struct {
	Request string
	Doc     integrations.Integration
}

const selectIntegrations = `SELECT request, doc FROM project_integrations`

func scanDeclared(r db.Row) (declaredRow, error) {
	var d declaredRow
	return d, r.Scan(&d.Request, &d.Doc)
}

func (s Store) SetIntegrations(project, request string, list []integrations.Integration) error {
	if err := checkProject(project); err != nil {
		return err
	}
	if problems := integrations.Check(list); len(problems) > 0 {
		return fmt.Errorf("the integrations are not valid: %s", strings.Join(problems, "; "))
	}
	now := time.Now().UTC().Truncate(time.Second)
	stmts := make([]db.Stmt, 0, len(list))
	for _, in := range list {
		stmts = append(stmts, db.Idem(`
INSERT INTO project_integrations (project, provider, request, doc, updated_at)
VALUES ($1, $2, $3, $4::jsonb, $5)
ON CONFLICT (project, provider) DO UPDATE SET request = EXCLUDED.request, doc = EXCLUDED.doc, updated_at = EXCLUDED.updated_at`,
			project, in.Provider, request, db.JSONValue{V: in}, now))
	}
	if len(stmts) == 0 {
		return nil
	}
	defer s.integrationCache().Drop(project)
	_, err := s.Home.DB.Batch(s.ctx(), stmts...)
	return err
}

func (s Store) integrationRows(where string, args ...any) ([]declaredRow, error) {
	res, err := s.Home.DB.Query(s.ctx(), selectIntegrations+where+` ORDER BY provider`, args...)
	if err != nil {
		return nil, err
	}
	return db.Collect(res, scanDeclared)
}

func (s Store) statusOf(rows []declaredRow, entries []Entry) []Declared {
	out := make([]Declared, 0, len(rows))
	for _, row := range rows {
		d := Declared{Integration: row.Doc, Request: row.Request}
		for _, name := range row.Doc.EnvVars {
			v := VarStatus{Name: name}
			for _, e := range entries {
				if e.Name == name {
					v.Set = e.Environments
				}
			}
			d.Vars = append(d.Vars, v)
		}
		out = append(out, d)
	}
	return out
}

const integrationsTTL = 5 * time.Second

func (s Store) integrationCache() *db.ReadCache[[]declaredRow] {
	return db.CacheOf[[]declaredRow](s.Home.DB, "project_integrations")
}

// projectIntegrations is what a project's specs declared, read once for a short while: the home page asks per
// conversation, and most projects declare nothing. A write through this process drops it.
func (s Store) projectIntegrations(project string) ([]declaredRow, error) {
	rows, _, err := s.integrationCache().Load(project, integrationsTTL, func() ([]declaredRow, bool, error) {
		rows, err := s.integrationRows(` WHERE project = $1`, project)
		return rows, true, err
	})
	return rows, err
}

func (s Store) Integrations(project string) ([]Declared, error) {
	if err := checkProject(project); err != nil {
		return nil, err
	}
	rows, err := s.projectIntegrations(project)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	entries, err := s.List(project)
	if err != nil {
		return nil, err
	}
	return s.statusOf(rows, entries), nil
}

// IntegrationsOf is the integrations the conversation's spec declared, with where each key stands; most conversations declare none.
func (s Store) IntegrationsOf(project, request string) ([]Declared, error) {
	if err := checkProject(project); err != nil {
		return nil, err
	}
	all, err := s.projectIntegrations(project)
	if err != nil {
		return nil, err
	}
	var rows []declaredRow
	for _, r := range all {
		if r.Request == request {
			rows = append(rows, r)
		}
	}
	if len(rows) == 0 {
		return nil, nil
	}
	entries, err := s.List(project)
	if err != nil {
		return nil, err
	}
	return s.statusOf(rows, entries), nil
}

func (s Store) integrationVars(project string) (map[string]bool, error) {
	rows, err := s.projectIntegrations(project)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, r := range rows {
		for _, v := range r.Doc.EnvVars {
			out[v] = true
		}
	}
	return out, nil
}

// Runtime returns the values of the project's integration variables for one environment, for the deployed site to read as
// secrets, and the integrations that still lack a value there. The values are registered for scrubbing.
func (s Store) Runtime(project, environment string) (secrets map[string]string, missing []Declared, err error) {
	if err := checkProject(project); err != nil {
		return nil, nil, err
	}
	rows, err := s.integrationRows(` WHERE project = $1`, project)
	if err != nil || len(rows) == 0 {
		return nil, nil, err
	}
	all, err := s.Resolve(project, environment)
	if err != nil {
		return nil, nil, err
	}
	secrets = map[string]string{}
	for _, d := range s.statusOf(rows, nil) {
		var gone []VarStatus
		for _, v := range d.Vars {
			val, ok := all[v.Name]
			if !ok {
				gone = append(gone, v)
				continue
			}
			secrets[v.Name] = val
			if len(val) >= minRedact {
				runner.RegisterSecret(val)
			}
		}
		if len(gone) > 0 {
			d.Vars = gone
			missing = append(missing, d)
		}
	}
	return secrets, missing, nil
}

func AddKeyAdvice(missing []Declared, environment string) string {
	parts := make([]string, 0, len(missing))
	for _, d := range missing {
		names := make([]string, 0, len(d.Vars))
		for _, v := range d.Vars {
			names = append(names, v.Name)
		}
		parts = append(parts, fmt.Sprintf("Add your %s key (%s)", d.Label(), strings.Join(names, ", ")))
	}
	return strings.Join(parts, "; ") + " in the project's Environment settings for " + environment + "."
}
