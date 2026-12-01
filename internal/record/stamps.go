package record

import "github.com/huyle-gradion/turbo-12f/internal/db"

// LogStamp says where a request's log stands: its last seq and the time of its last event (Unix ns), as EventsStat
// reports them for one request.
type LogStamp struct {
	Seq, ModNano int64
}

// LogStamps is EventsStat of every conversation, in one request.
func (h Home) LogStamps() (map[string]LogStamp, error) {
	res, err := h.DB.Query(h.ctx(), `SELECT request_id, last_seq, coalesce(extract(epoch FROM last_event_at) * 1e9, 0)::bigint FROM conversations`)
	if err != nil {
		return nil, err
	}
	out := make(map[string]LogStamp, res.Len())
	return out, res.Each(func(r db.Row) error {
		var id string
		var s LogStamp
		if err := r.Scan(&id, &s.Seq, &s.ModNano); err != nil {
			return err
		}
		out[id] = s
		return nil
	})
}
