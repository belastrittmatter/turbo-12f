package access

import (
	"encoding/json"
	"errors"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

type teamAcceptance struct {
	To    string `json:"-"`
	ID    string `json:"id"`
	Team  string `json:"team"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

func putAcceptance(a teamAcceptance) db.Stmt {
	return db.S(`INSERT INTO documents (kind, key, doc)
VALUES ($1, $2, jsonb_build_object('accepted', jsonb_build_array($3::jsonb)))
ON CONFLICT (kind, key) DO UPDATE SET
  doc = documents.doc || jsonb_build_object('accepted', jsonb_path_query_array(
    (EXCLUDED.doc->'accepted') || COALESCE(documents.doc->'accepted', '[]'::jsonb), '$[0 to 49]')),
  rev = documents.rev + 1, updated_at = now()`, docNotifications, a.To, a)
}

type NotificationState struct {
	Read      map[string]int64 `json:"read,omitempty"`
	Dismissed map[string]int64 `json:"dismissed,omitempty"`
	Accepted  []teamAcceptance `json:"accepted,omitempty"`
}

func (s Store) ReadNotifications(email string) (NotificationState, error) {
	email = Normalize(email)
	if email == "" {
		return NotificationState{}, nil
	}
	doc, err := s.DB.GetDoc(bg(), docNotifications, email)
	if errors.Is(err, db.ErrNotFound) {
		return NotificationState{}, nil
	}
	if err != nil {
		return NotificationState{}, err
	}
	var st NotificationState
	err = doc.Decode(&st)
	return st, err
}

func (s Store) UpdateNotifications(email string, fn func(*NotificationState)) error {
	email = Normalize(email)
	if email == "" {
		return ErrBadEmail
	}
	_, err := s.DB.UpdateDoc(bg(), docNotifications, email, func(cur json.RawMessage, exists bool) (any, error) {
		var st NotificationState
		if exists {
			if err := json.Unmarshal(cur, &st); err != nil {
				return nil, err
			}
		}
		if st.Read == nil {
			st.Read = map[string]int64{}
		}
		if st.Dismissed == nil {
			st.Dismissed = map[string]int64{}
		}
		fn(&st)
		return st, nil
	})
	return err
}
