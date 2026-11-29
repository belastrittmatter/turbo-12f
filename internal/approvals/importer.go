package approvals

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/db/importer"
)

func init() { importer.Register("approvals", importer.OrderObserver, importApprovals) }

// importApprovals loads access/mode.json and approvals/<hour>/<id>.json (with <id>.decision.json) of an old home.
// An ask the database already has is left as it is.
func importApprovals(ctx context.Context, e *importer.Env) error {
	var mode any
	if found, err := e.ReadJSON("access/mode.json", &mode); err != nil {
		e.Warnf("access/mode.json left out: %v", err)
	} else if found {
		if err := e.PutDoc(ctx, ModeKind, "", mode); err != nil {
			return err
		}
	}
	hours, err := e.ReadDir("approvals")
	if err != nil {
		return err
	}
	var stmts []db.Stmt
	for _, h := range hours {
		if !h.IsDir() {
			continue
		}
		files, err := e.ReadDir("approvals/" + h.Name())
		if err != nil {
			return err
		}
		for _, f := range files {
			id, ok := strings.CutSuffix(f.Name(), ".json")
			if !ok || strings.HasSuffix(f.Name(), decisionSuffix) || !validID(id) {
				continue
			}
			var a Approval
			if _, err := e.ReadJSON("approvals/"+h.Name()+"/"+f.Name(), &a); err != nil {
				e.Warnf("approvals/%s/%s left out: %v", h.Name(), f.Name(), err)
				continue
			}
			a.ID, a.Decision = id, nil
			doc, _ := json.Marshal(a)
			asked, err := time.Parse(time.RFC3339, a.AskedAt)
			if err != nil {
				asked = time.Unix(0, askedNanos(id))
			}
			var d Decision
			found, err := e.ReadJSON("approvals/"+h.Name()+"/"+id+decisionSuffix, &d)
			if err != nil {
				e.Warnf("approvals/%s/%s%s left out: %v", h.Name(), id, decisionSuffix, err)
				found = false
			}
			if !found {
				stmts = append(stmts, db.Idem(`
INSERT INTO approvals (id, request_id, lane, role, doc, asked_at) VALUES ($1, $2, $3, $4, $5::jsonb, $6)
ON CONFLICT (id) DO NOTHING`, id, a.Request, a.Lane, a.Role, json.RawMessage(doc), asked.UTC()))
				continue
			}
			decided, err := time.Parse(time.RFC3339, d.At)
			if err != nil {
				decided = asked
			}
			dec, _ := json.Marshal(d)
			stmts = append(stmts, db.Idem(`
INSERT INTO approvals (id, request_id, lane, role, state, doc, decision, asked_at, decided_at)
VALUES ($1, $2, $3, $4, $5, $6::jsonb, $7::jsonb, $8, $9)
ON CONFLICT (id) DO NOTHING`, id, a.Request, a.Lane, a.Role, string(d.Decision), json.RawMessage(doc), json.RawMessage(dec), asked.UTC(), decided.UTC()))
		}
	}
	e.Count("approvals", len(stmts))
	return e.Exec(ctx, stmts...)
}
