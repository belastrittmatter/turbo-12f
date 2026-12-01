package record

import "github.com/huyle-gradion/turbo-12f/internal/db"

// DeleteRequest removes a conversation and everything recorded under it: its event log, files, lane records, role
// reports, decisions and role-context state. Evidence blobs it pointed at stay (they are content-addressed and may be
// shared); the metrics rows of its runs stay too, as history of the work done.
func (h Home) DeleteRequest(req string) error {
	if err := checkID("request", req); err != nil {
		return err
	}
	h.eventCache().forget(req)
	h.blobSnapshots().forget(req)
	if err := h.DB.PurgeEvents(h.ctx(), RequestStream(req)); err != nil {
		return err
	}
	_, err := h.DB.Batch(h.ctx(),
		db.Idem(`DELETE FROM files WHERE scope = $1`, RequestScope(req)),
		db.Idem(`DELETE FROM lanes WHERE owner = $1`, req),
		db.Idem(`DELETE FROM role_reports WHERE request_id = $1`, req),
		db.Idem(`DELETE FROM decisions WHERE scope = $1`, req),
		db.Idem(`DELETE FROM documents WHERE kind = 'context-state' AND key = $1`, req),
		db.Idem(`DELETE FROM documents WHERE kind = $2 AND key = $1`, req, KindLogSnapshot),
		db.Idem(`DELETE FROM documents WHERE kind = $2 AND starts_with(key, $1 || '/')`, req, KindLogBlobs),
		db.Idem(`DELETE FROM conversations WHERE request_id = $1`, req))
	return err
}
