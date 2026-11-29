package uistate

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("ui", importer.OrderUI, importUI) }

var requestID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// importUI loads what an old home's UI kept: each conversation's ui-meta.json, access/agent.json and
// access/inbox-sent.json.
func importUI(ctx context.Context, e *importer.Env) error {
	dirs, err := e.ReadDir("requests")
	if err != nil {
		return err
	}
	var stmts []db.Stmt
	for _, d := range dirs {
		if !d.IsDir() || !requestID.MatchString(d.Name()) {
			continue
		}
		var m struct {
			Title    string `json:"title"`
			Pinned   bool   `json:"pinned"`
			Archived bool   `json:"archived"`
		}
		found, err := e.ReadJSON("requests/"+d.Name()+"/ui-meta.json", &m)
		if err != nil {
			e.Warnf("requests/%s/ui-meta.json left out: %v", d.Name(), err)
			continue
		}
		if !found {
			continue
		}
		e.Count("conversation settings", 1)
		stmts = append(stmts, db.Idem(`
UPDATE conversations SET pinned = $2, archived = $3,
  doc = CASE WHEN $4::text = '' THEN doc - 'ui_title' ELSE jsonb_set(doc, '{ui_title}', to_jsonb($4::text)) END
WHERE request_id = $1`, d.Name(), m.Pinned, m.Archived, strings.TrimSpace(m.Title)))
	}
	if err := e.Exec(ctx, stmts...); err != nil {
		return err
	}
	var agent json.RawMessage
	if found, err := e.ReadJSON("access/agent.json", &agent); err != nil {
		return err
	} else if found {
		if err := e.PutDoc(ctx, KindAgent, "", agent); err != nil {
			return err
		}
	}
	var sent map[string][]string
	if found, err := e.ReadJSON("access/inbox-sent.json", &sent); err != nil {
		return err
	} else if found {
		return e.PutDoc(ctx, KindInboxSent, "", sent)
	}
	return nil
}
