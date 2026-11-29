package ui

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const InboxEvery = 5 * time.Minute

func (s *Server) inboxSentPath() string { return filepath.Join(s.Access.Dir, "inbox-sent.json") }

func (s *Server) MailInbox() error {
	st, err := s.Access.Read()
	if err != nil {
		return err
	}
	sent := map[string][]string{}
	if err := store.LoadJSON(s.inboxSentPath(), &sent); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	now := map[string][]string{}
	for _, u := range st.Users {
		items, failed, err := s.userInbox(st, u)
		if err != nil {
			fmt.Fprintf(s.Log, "t12 ui: inbox of %s: %v\n", u.Email, err)
			now[u.Email] = sent[u.Email]
			continue
		}
		for _, k := range sent[u.Email] {
			if slices.ContainsFunc(failed, func(id string) bool { return strings.HasPrefix(k, id+"|") }) {
				now[u.Email] = append(now[u.Email], k)
			}
		}
		var fresh []InboxItem
		for _, it := range items {
			key := it.Request + "|" + it.What
			now[u.Email] = append(now[u.Email], key)
			if !slices.Contains(sent[u.Email], key) {
				fresh = append(fresh, it)
			}
		}
		if len(fresh) == 0 {
			continue
		}
		var b strings.Builder
		b.WriteString("Waiting for you in the factory:\n\n")
		for _, it := range fresh {
			fmt.Fprintf(&b, "- %s (%s)\n  %s/r/%s/release\n", it.What, it.Title, strings.TrimRight(s.BaseURL, "/"), it.Request)
		}
		subject := fmt.Sprintf("Needs you: %d item(s)", len(fresh))
		if s.Mail == nil {
			fmt.Fprintf(s.Log, "t12 ui: no SMTP set up; %s: %s\n%s", u.Email, subject, b.String())
			continue
		}
		if err := s.Mail(u.Email, subject, b.String()); err != nil {
			fmt.Fprintf(s.Log, "t12 ui: mail to %s failed: %v\n", u.Email, err)
			now[u.Email] = slices.DeleteFunc(now[u.Email], func(k string) bool {
				return slices.ContainsFunc(fresh, func(it InboxItem) bool { return it.Request+"|"+it.What == k })
			})
		}
	}
	return store.SaveJSON(s.inboxSentPath(), now)
}

func (s *Server) userInbox(st access.State, u access.User) (items []InboxItem, failed []string, err error) {
	visible, warnings, err := access.VisibleWithWarnings(s.Home, st, u)
	if err != nil {
		return nil, nil, err
	}
	s.logWarnings("inbox of "+u.Email, warnings)
	gates := map[string]gateEntry{}
	for _, id := range slices.Sorted(maps.Keys(visible)) {
		status, err := s.Home.Status(id)
		if err == nil {
			var more []InboxItem
			more, err = s.inboxOf(st, viewer{User: u}, requestRow{ID: id, Title: status.Title, Project: visible[id]}, gates)
			items = append(items, more...)
		}
		if err != nil {
			fmt.Fprintf(s.Log, "t12 ui: inbox of %s, request %s: %v\n", u.Email, id, err)
			failed = append(failed, id)
		}
	}
	return items, failed, nil
}
