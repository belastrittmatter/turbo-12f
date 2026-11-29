package projectenv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("projectenv", importer.OrderProjectEnv, importProjectEnv) }

// oldVar and oldFile are the sealed variables an old home kept in project-env/<project>.json.
type oldVar struct {
	Name         string   `json:"name"`
	Environments []string `json:"environments"`
	Nonce        string   `json:"nonce"`
	Cipher       string   `json:"cipher"`
	UpdatedAt    string   `json:"updated_at"`
	UpdatedBy    string   `json:"updated_by"`
}

type oldFile struct {
	Project string   `json:"project"`
	Vars    []oldVar `json:"vars"`
}

// importProjectEnv copies the ciphertexts of project-env/*.json into project_env_vars as they are: nothing is
// re-encrypted. Every variable is opened with the key in T12_PROJECT_ENV_KEY first, so a key that does not belong
// to the old home is reported before a single row is written. The old key file is never read or printed: to carry
// it over, set T12_PROJECT_ENV_KEY to the base64 of project-env/key.
func importProjectEnv(ctx context.Context, e *importer.Env) error {
	entries, err := e.ReadDir("project-env")
	if err != nil {
		return err
	}
	var files []oldFile
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		var f oldFile
		if found, err := e.ReadJSON("project-env/"+ent.Name(), &f); err != nil || !found {
			if err != nil {
				return err
			}
			continue
		}
		if f.Project == "" {
			f.Project = strings.TrimSuffix(ent.Name(), ".json")
		}
		files = append(files, f)
	}
	if len(files) == 0 {
		return nil
	}
	g, err := Store{}.aead()
	if err != nil {
		if errors.Is(err, ErrNoKey) {
			return fmt.Errorf("%w; set it to the base64 of the old home's project-env/key (base64 -w0 FILE) and import again", err)
		}
		return err
	}
	var stmts []db.Stmt
	for _, f := range files {
		if err := checkProject(f.Project); err != nil {
			e.Warnf("project-env file for %q skipped: %v", f.Project, err)
			continue
		}
		for _, v := range f.Vars {
			s := sealed{Name: v.Name, Environments: v.Environments, Nonce: v.Nonce, Cipher: v.Cipher, UpdatedBy: v.UpdatedBy}
			if _, err := open(g, f.Project, s); err != nil {
				return fmt.Errorf("project %s: %w", f.Project, err)
			}
			at, perr := time.Parse(time.RFC3339, v.UpdatedAt)
			if perr != nil {
				at = time.Now().UTC()
			}
			envs, _ := json.Marshal(v.Environments)
			stmts = append(stmts, db.Idem(`
INSERT INTO project_env_vars (project, name, environments, nonce, cipher, updated_at, updated_by)
VALUES ($1, $2, $3::jsonb, $4, $5, $6, $7)
ON CONFLICT (project, name) DO UPDATE SET environments = EXCLUDED.environments, nonce = EXCLUDED.nonce,
    cipher = EXCLUDED.cipher, updated_at = EXCLUDED.updated_at, updated_by = EXCLUDED.updated_by`,
				f.Project, v.Name, string(envs), v.Nonce, v.Cipher, at, v.UpdatedBy))
			e.Count("project variables", 1)
		}
	}
	return e.Exec(ctx, stmts...)
}
