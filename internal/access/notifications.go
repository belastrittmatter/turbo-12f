package access

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

type NotificationState struct {
	Read      map[string]int64 `json:"read,omitempty"`
	Dismissed map[string]int64 `json:"dismissed,omitempty"`
}

func NotificationsPath(accessDir, email string) string {
	return filepath.Join(accessDir, "notifications", hash(Normalize(email))+".json")
}

func (s Store) notificationsPath(email string) string {
	return NotificationsPath(s.Dir, email)
}

func (s Store) ReadNotifications(email string) (NotificationState, error) {
	email = Normalize(email)
	if email == "" {
		return NotificationState{}, nil
	}
	var st NotificationState
	err := store.LoadJSON(s.notificationsPath(email), &st)
	if errors.Is(err, os.ErrNotExist) {
		return NotificationState{}, nil
	}
	if err != nil {
		return NotificationState{}, err
	}
	return st, nil
}

func (s Store) UpdateNotifications(email string, fn func(*NotificationState)) error {
	email = Normalize(email)
	if email == "" {
		return ErrBadEmail
	}
	path := s.notificationsPath(email)
	if err := store.MkdirPrivate(filepath.Dir(path)); err != nil {
		return err
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	st, err := s.ReadNotifications(email)
	if err != nil {
		return err
	}
	if st.Read == nil {
		st.Read = map[string]int64{}
	}
	if st.Dismissed == nil {
		st.Dismissed = map[string]int64{}
	}
	fn(&st)
	return store.SaveJSON(path, st)
}
