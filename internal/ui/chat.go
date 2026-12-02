package ui

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/chatdb"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	rolecontext "github.com/huyle-gradion/turbo-12f/internal/roles/context"
)

const (
	chatTimeout        = 8 * time.Second
	chatDrainEvery     = 30 * time.Second
	chatGrantEvery     = 5 * time.Minute
	chatGrantRefresh   = 30 * time.Minute
	chatSendTimeout    = 2 * time.Minute
	chatMaxRemembered  = 4096
	chatFactoryProbe   = 5 * time.Second
	chatPhotosNeedCopy = "Photos need the factory, which is unreachable right now. Send the words alone, or try again in a moment."
)

// chatRuntime is the Server's memory of what it already copied to the chat database, so a page that is polled does
// not write the same transcript again.
type chatRuntime struct {
	mu       sync.Mutex
	mirrored map[string]uint64
	granted  map[string]time.Time
	stop     context.CancelFunc
	done     sync.WaitGroup
	draining atomic.Bool
}

func (c *chatRuntime) seen(id string, sum uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mirrored[id] == sum
}

func (c *chatRuntime) markSeen(id string, sum uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.mirrored == nil || len(c.mirrored) >= chatMaxRemembered {
		c.mirrored = map[string]uint64{}
	}
	c.mirrored[id] = sum
}

func (c *chatRuntime) due(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if last, ok := c.granted[key]; ok && time.Since(last) < chatGrantEvery {
		return false
	}
	if c.granted == nil || len(c.granted) >= chatMaxRemembered {
		c.granted = map[string]time.Time{}
	}
	c.granted[key] = time.Now()
	return true
}

func entriesSum(entries []chatdb.Entry) uint64 {
	h := fnv.New64a()
	for _, e := range entries {
		fmt.Fprintf(h, "%s|%d|%s|%d|%d|%s|%s|%s\x00", e.From, e.Turn, e.Writer, e.At.UnixMicro(), e.Took, e.Text, e.Images, e.Answers)
	}
	return h.Sum64()
}

// chatAfterPage runs after the factory answered a conversation page: it remembers who may read the conversation,
// copies the transcript into the chat database when it changed, and shows the messages still queued there.
func (s *Server) chatAfterPage(v viewer, a reqAccess, msgs []rolecontext.Message, events []record.Event, page *conversationPage) {
	if s.Chat == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), chatTimeout)
	defer cancel()
	s.rememberChatGrant(ctx, v, a)
	mirrored := true
	if entries := chatdb.Entries(msgs, events); len(entries) > 0 {
		if sum := entriesSum(entries); !s.chat.seen(a.ID, sum) {
			if _, err := s.Chat.Mirror(ctx, a.ID, entries); err != nil {
				fmt.Fprintf(s.Log, "t12 ui: chat database: mirror %s: %v\n", a.ID, err)
				mirrored = false
			} else {
				s.chat.markSeen(a.ID, sum)
			}
		}
	}
	unplaced, err := s.Chat.Unplaced(ctx, a.ID)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: chat database: messages of %s: %v\n", a.ID, err)
		return
	}
	var queued bool
	for _, m := range unplaced {
		queued = queued || m.Delivery != chatdb.Delivered
	}
	if !mirrored {
		// a message the factory took may already be among the factory's messages, so only the unsent ones are safe to add
		unplaced = slices.DeleteFunc(unplaced, func(m chatdb.Message) bool { return m.Delivery == chatdb.Delivered })
	}
	appendQueued(page, unplaced, v.User.Email)
	if queued {
		go s.drainChat(context.WithoutCancel(ctx))
	}
}

func appendQueued(page *conversationPage, queued []chatdb.Message, email string) {
	turn := 0
	for _, m := range page.Messages {
		turn = max(turn, m.Turn)
	}
	for _, m := range queued {
		turn++
		page.Messages = append(page.Messages, chatMessage(m, turn, email))
	}
}

func (s *Server) rememberChatGrant(ctx context.Context, v viewer, a reqAccess) {
	key := chatdb.SessionKey(v.Session)
	if !s.chat.due(key + "|" + a.ID) {
		return
	}
	g := chatdb.Grant{Email: v.User.Email, Operator: v.User.Operator, Answer: s.mayWrite(a) == ""}
	for _, req := range []string{"", a.ID} {
		if err := s.Chat.Remember(ctx, key, req, g, chatGrantRefresh); err != nil {
			fmt.Fprintf(s.Log, "t12 ui: chat database: remember session: %v\n", err)
			return
		}
	}
}

func (s *Server) forgetChatSession(session string) {
	if s.Chat == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), chatTimeout)
	defer cancel()
	if err := s.Chat.Forget(ctx, chatdb.SessionKey(session)); err != nil {
		fmt.Fprintf(s.Log, "t12 ui: chat database: forget session: %v\n", err)
	}
}

// submitChatAnswer is a person's message in an existing conversation when the chat database is configured: it is
// stored there first, then handed to the factory. If the factory cannot take it now it stays queued and the person's
// message is still accepted; if the factory refuses it, the stored copy is dropped and the refusal is returned.
func (s *Server) submitChatAnswer(a reqAccess, v viewer, text string) error {
	ctx, cancel := context.WithTimeout(context.Background(), chatSendTimeout)
	defer cancel()
	email := v.User.Email
	sub := turnSubmission{text: text}
	aiErr := s.classifySend(s.requireAI(email))
	if aiErr != nil && !chatdb.Down(aiErr) {
		return aiErr
	}
	m, err := s.Chat.Post(ctx, chatdb.Draft{Request: a.ID, Writer: email, Text: text})
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: chat database: %v; sending to the factory directly\n", err)
		if aiErr != nil {
			return aiErr
		}
		return s.deliverAnswer(a, v, sub, false)
	}
	if aiErr != nil {
		return nil
	}
	delivered, err := s.Chat.Deliver(ctx, m, func(context.Context, chatdb.Message) error {
		return s.classifySend(s.deliverAnswer(a, v, sub, false))
	})
	switch {
	case delivered:
		if err != nil {
			fmt.Fprintf(s.Log, "t12 ui: chat database: mark %s delivered: %v\n", m.Key, err)
		}
		return nil
	case err == nil:
		return nil
	case chatdb.Down(err):
		fmt.Fprintf(s.Log, "t12 ui: message %s of %s queued: %v\n", m.Key, a.ID, err)
		return nil
	}
	dctx, dcancel := context.WithTimeout(context.WithoutCancel(ctx), chatTimeout)
	defer dcancel()
	if derr := s.Chat.Discard(dctx, m, err); derr != nil {
		fmt.Fprintf(s.Log, "t12 ui: chat database: discard %s: %v\n", m.Key, derr)
	}
	return err
}

// classifySend marks a delivery failure that only says "not now" (the factory database is down, the conversation is
// busy, the factory is restarting) as transient, so the message waits instead of counting against its attempts.
func (s *Server) classifySend(err error) error {
	if err == nil || chatdb.Down(err) {
		return err
	}
	if errors.Is(err, errBlocked) || errors.Is(err, errDraining) || s.factoryDown() {
		return fmt.Errorf("%w: %v", db.ErrTransient, err)
	}
	return err
}

func (s *Server) factoryDown() bool {
	ctx, cancel := context.WithTimeout(context.Background(), chatFactoryProbe)
	defer cancel()
	_, err := s.Home.DB.Query(ctx, `SELECT 1`)
	return err != nil
}

// chatSend hands a queued message to the factory on behalf of the person who wrote it. A message whose earlier try
// may have landed is first looked for in the factory's log, so it is never sent twice.
func (s *Server) chatSend(ctx context.Context, m chatdb.Message) error {
	if m.Attempts > 1 || m.LastError != "" {
		landed, err := s.factoryHasInput(m)
		if err != nil {
			return s.classifySend(err)
		}
		if landed {
			return nil
		}
	}
	email := m.Writer
	if err := s.requireAI(email); err != nil {
		return s.classifySend(err)
	}
	return s.classifySend(s.deliverAnswer(reqAccess{ID: m.Request}, viewer{User: access.User{Email: email}}, turnSubmission{text: m.Text}, false))
}

func (s *Server) factoryHasInput(m chatdb.Message) (bool, error) {
	fresh := record.Home{DB: s.Home.DB, Dir: s.Home.Dir}
	events, err := fresh.Events(m.Request)
	if err != nil {
		return false, err
	}
	since := float64(m.FirstTry.Unix()) - 5
	for _, e := range events {
		if e.Type != record.EvInput || e.TS < since {
			continue
		}
		text, _ := e.Detail["text"].(string)
		by, _ := e.Detail["by"].(string)
		if strings.TrimSpace(text) == m.Text && strings.TrimPrefix(by, "person:") == m.Writer {
			return true, nil
		}
	}
	return false, nil
}

func (s *Server) startChatDrain() {
	if s.Chat == nil || s.chat.stop != nil {
		return
	}
	ctx, stop := context.WithCancel(context.Background())
	s.chat.stop = stop
	s.chat.done.Go(func() {
		tick := time.NewTicker(chatDrainEvery)
		defer tick.Stop()
		for {
			s.drainChat(ctx)
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
		}
	})
}

func (s *Server) stopChatDrain() {
	if s.chat.stop != nil {
		s.chat.stop()
		s.chat.done.Wait()
	}
}

// drainChat delivers the queued messages, one pass at a time per process.
func (s *Server) drainChat(ctx context.Context) {
	if s.Chat == nil || !s.chat.draining.CompareAndSwap(false, true) {
		return
	}
	defer s.chat.draining.Store(false)
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	if n, err := s.Chat.Drain(ctx, s.chatSend); err != nil && ctx.Err() == nil {
		if !chatdb.Down(err) {
			fmt.Fprintf(s.Log, "t12 ui: chat database: deliver queued messages: %v\n", err)
		}
	} else if n > 0 {
		fmt.Fprintf(s.Log, "t12 ui: delivered %d queued message(s) to the factory\n", n)
	}
}
