package chatdb

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

// Entries turns the factory's view of a conversation (its messages and its event log) into mirror entries. The
// person's time and writer come from the input event of the turn, the factory's from the draft it wrote for it.
func Entries(msgs []rolecontext.Message, events []record.Event) []Entry {
	type turn struct {
		by      string
		sentAt  float64
		replyTS float64
	}
	turns := map[int]*turn{}
	at := func(n int) *turn {
		if turns[n] == nil {
			turns[n] = &turn{}
		}
		return turns[n]
	}
	for _, e := range events {
		n, ok := e.Detail["turn"].(float64)
		if !ok {
			continue
		}
		switch {
		case e.Type == record.EvInput:
			t := at(int(n))
			t.by, _ = e.Detail["by"].(string)
			t.sentAt = e.TS
		case e.Type == record.EvSpecWritten && e.Detail["draft"] == true:
			at(int(n)).replyTS = e.TS
		}
	}
	stamp := func(ts float64) time.Time {
		if ts <= 0 {
			return time.Time{}
		}
		return time.UnixMicro(int64(ts * 1e6))
	}
	out := make([]Entry, 0, len(msgs))
	for _, m := range msgs {
		if m.Turn <= 0 {
			continue
		}
		t := at(m.Turn)
		e := Entry{From: FromFactory, Turn: m.Turn, Text: m.Text, At: stamp(t.replyTS)}
		if m.From == FromPerson {
			e.From, e.Writer, e.At = FromPerson, t.by, stamp(t.sentAt)
		} else if t.sentAt > 0 && t.replyTS > t.sentAt {
			e.Took = int64(t.replyTS - t.sentAt + 0.5)
		}
		if len(m.Images) > 0 {
			imgs := make([]Image, len(m.Images))
			for i, im := range m.Images {
				imgs[i] = Image{Name: im.Name, MIMEType: im.MIMEType, Bytes: im.Ref.Bytes, File: filepath.Base(im.Ref.Path)}
			}
			e.Images = mustJSON(imgs)
		}
		if len(m.Questions) > 0 {
			e.Questions = mustJSON(m.Questions)
		}
		if len(m.Answers) > 0 {
			e.Answers = mustJSON(m.Answers)
		}
		out = append(out, e)
	}
	return out
}

func mustJSON(v any) json.RawMessage {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return raw
}

// ReadFactory reads one conversation's transcript from the factory database.
func ReadFactory(home record.Home, request string) ([]Entry, error) {
	c, err := rolecontext.View(home, request)
	if err != nil {
		return nil, err
	}
	if len(c.Messages) == 0 {
		return nil, nil
	}
	events, err := home.Events(request)
	if err != nil {
		return nil, err
	}
	return Entries(c.Messages, events), nil
}

// BackfillReport says what a backfill did.
type BackfillReport struct {
	Conversations int
	Messages      int
	Written       int
	Failed        map[string]error
}

// Backfill copies every conversation's transcript from the factory database into the chat database. It is idempotent
// and resumable: running it again writes only what changed. A conversation that cannot be read or written is
// reported and the rest continue.
func Backfill(ctx context.Context, home record.Home, s *Store, log func(format string, args ...any)) (BackfillReport, error) {
	requests, err := home.Requests()
	if err != nil {
		return BackfillReport{Failed: map[string]error{}}, fmt.Errorf("list conversations: %w", err)
	}
	return BackfillFrom(ctx, s, requests, func(id string) ([]Entry, error) { return ReadFactory(home, id) }, log)
}

// BackfillFrom is Backfill for any source of transcripts.
func BackfillFrom(ctx context.Context, s *Store, requests []string, read func(request string) ([]Entry, error), log func(format string, args ...any)) (BackfillReport, error) {
	rep := BackfillReport{Failed: map[string]error{}}
	if err := s.ready(ctx); err != nil {
		return rep, err
	}
	for _, id := range requests {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		entries, err := read(id)
		if err == nil {
			var n int
			n, err = s.Mirror(ctx, id, entries)
			rep.Messages += len(entries)
			rep.Written += n
		}
		if err != nil {
			rep.Failed[id] = err
			if log != nil {
				log("  %s: %v", id, err)
			}
			continue
		}
		rep.Conversations++
		if log != nil && len(entries) > 0 {
			log("  %s: %d messages", id, len(entries))
		}
	}
	return rep, nil
}
