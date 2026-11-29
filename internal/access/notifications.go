package access

import (
	"encoding/json"
	"errors"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

type NotificationState struct {
	Read      map[string]int64 `json:"read,omitempty"`
	Dismissed map[string]int64 `json:"dismissed,omitempty"`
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
	return st, doc.Decode(&st)
}

// UpdateNotifications applies fn to the account's read and dismissed marks. fn may run again when another writer
// got in between, so it must derive its change from its argument.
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
