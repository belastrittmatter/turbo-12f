package observer_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/record/recordtest"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

func setupObserverProfileHome(t *testing.T, opener string) (record.Home, access.Store) {
	t.Helper()
	h := recordtest.New(t)
	repo := filepath.Join(t.TempDir(), "bakery")
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".t12", "config.json"), []byte(`{"name":"bakery"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(req, map[string]any{"title": "Reader comments", "opened_by": opener}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(req, record.Event{Type: record.EvProjectBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
	writeConversation(t, h, map[string]any{
		"version": 1, "turns": 1,
		"messages": []map[string]any{
			{"from": "person", "text": "Header styling", "turn": 1},
			{"from": "factory", "text": "Which accent color and copy tone?", "turn": 1},
		},
	})
	acc := access.Open(h.DB)
	boot, err := acc.Bootstrap()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := acc.Redeem(boot, op, ""); err != nil {
		t.Fatal(err)
	}
	opUser := access.User{Email: op, Operator: true}
	if _, err := acc.CreateTeam(opUser, "bakery-team", "Bakery", ""); err != nil {
		t.Fatal(err)
	}
	if err := acc.AssignProjectToTeam(opUser, "bakery", "bakery-team"); err != nil {
		t.Fatal(err)
	}
	if err := connections.Open(h).Save(op, connections.Omp, map[string]string{connections.FieldAnthropicKey: "sk-ant-fake-" + strings.Repeat("k", 20)}, "", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if err := uistate.Open(h.DB).SetAgent(context.Background(), map[string]string{"harness": "omp", "model": "fake/model"}); err != nil {
		t.Fatal(err)
	}
	if err := observer.WriteSetting(h, observer.Setting{On: true, By: op, Projects: []string{"bakery"}}); err != nil {
		t.Fatal(err)
	}
	return h, acc
}

func TestObserverInjectsActingUserProfileFallbackAndDegradesGracefully(t *testing.T) {
	t.Parallel()

	t.Run("opener profile takes precedence over operator profile and informs SessionDecider", func(t *testing.T) {
		t.Parallel()
		const author = "author@example.com"
		h, acc := setupObserverProfileHome(t, "person:"+author)
		link, err := acc.Invite(access.User{Email: op, Operator: true}, "bakery", author, access.TeamDeveloper, access.InviteOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := acc.Redeem(link, "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := acc.SaveProfile(op, access.UserProfile{DisplayName: "OpOnly", TradeoffPriority: "Polish first"}, true); err != nil {
			t.Fatal(err)
		}
		if _, err := acc.SaveProfile(author, access.UserProfile{
			DisplayName:       "AuthorName",
			TradeoffPriority:  "Simple over feature-rich",
			AlwaysAccept:      "Green accents",
			ObserverMayAnswer: "Colors and copy tone",
		}, true); err != nil {
			t.Fatal(err)
		}

		var mu sync.Mutex
		var capturedPrompt string
		decider := observer.SessionDecider(h, readonlysession.Options{
			Harness: "omp",
			Model:   "fake/model",
			Session: func(spec omprpc.Spec) omprpc.Outcome {
				mu.Lock()
				capturedPrompt = spec.Prompt
				mu.Unlock()
				_, raw, _ := strings.Cut(spec.Prompt, "--- the item (JSON) ---\n")
				var payload struct {
					Kind           observer.Kind  `json:"kind"`
					UserProfileFor string         `json:"user_profile_for"`
					UserProfile    map[string]any `json:"user_profile"`
					Read           []string       `json:"read"`
				}
				if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &payload); err != nil {
					return omprpc.Outcome{Status: "error", Detail: err.Error()}
				}
				if payload.Kind != observer.Answer || payload.UserProfileFor != author || profileName(payload.UserProfile) != "AuthorName" || len(payload.Read) == 0 {
					return omprpc.Outcome{Status: "error", Detail: "missing author profile in answer payload"}
				}
				ok, msg, _ := spec.OnCall(observer.Tool, map[string]any{
					"action":   "answer",
					"text":     "Keep it simple and use the green accent.",
					"options":  []any{"answer using the profile", "decide-for-me"},
					"reason":   "Author profile prefers simple over feature-rich and accepts green accents.",
					"evidence": []any{payload.Read[0]},
				})
				if !ok {
					return omprpc.Outcome{Status: "error", Detail: msg}
				}
				return omprpc.Outcome{Status: omprpc.StatusAccepted}
			},
		})

		var out strings.Builder
		var actedText string
		loop := &observer.Loop{
			Home: h,
			Log:  &out,
			Act: func(by string, _ bool) (observer.Actor, error) {
				return stubActor{by: by, rights: observer.Rights{Editor: true, Acceptor: true, Run: true}, onAnswer: func(s string) { actedText = s }}, nil
			},
			Decide: decider,
		}
		if err := loop.Tick(); err != nil {
			t.Fatalf("Tick failed: %v", err)
		}
		if actedText != "Keep it simple and use the green accent." {
			t.Fatalf("acted answer = %q", actedText)
		}
		if !strings.Contains(capturedPrompt, "AuthorName") || !strings.Contains(capturedPrompt, "Simple over feature-rich") || strings.Contains(capturedPrompt, "OpOnly") {
			t.Fatalf("prompt did not prefer author profile over operator profile:\n%s", capturedPrompt)
		}
	})

	t.Run("falls back to operator profile when opener has none", func(t *testing.T) {
		t.Parallel()
		h, acc := setupObserverProfileHome(t, "person:author@example.com")
		if _, err := acc.SaveProfile(op, access.UserProfile{DisplayName: "FallbackOp", TradeoffPriority: "Speed first"}, true); err != nil {
			t.Fatal(err)
		}

		var gotItem observer.Item
		loop := &observer.Loop{
			Home: h,
			Act: func(by string, _ bool) (observer.Actor, error) {
				return stubActor{by: by, rights: observer.Rights{Editor: true}}, nil
			},
			Decide: func(it observer.Item) (observer.Choice, error) {
				gotItem = it
				return observer.Choice{
					Action:   observer.ActAnswer,
					Text:     "Playful copy",
					Options:  []string{"answer playful", "decide-for-me"},
					Reason:   "Fallback operator profile prefers speed first.",
					Evidence: []string{it.Evidence[0]},
				}, nil
			},
		}
		if err := loop.Tick(); err != nil {
			t.Fatal(err)
		}
		if gotItem.Kind != observer.Answer || gotItem.UserProfileFor != op || profileName(gotItem.UserProfile) != "FallbackOp" {
			t.Fatalf("fallback profile = kind:%q for:%q profile:%v, want answer/%q", gotItem.Kind, gotItem.UserProfileFor, gotItem.UserProfile, op)
		}
	})

	t.Run("corrupt profile logs warning and degrades safely without crashing", func(t *testing.T) {
		t.Parallel()
		h, _ := setupObserverProfileHome(t, "")
		if _, err := h.DB.PutDoc(context.Background(), "user-profile", op, "{corrupt json", db.Any); err != nil {
			t.Fatal(err)
		}

		var out strings.Builder
		var gotItem observer.Item
		loop := &observer.Loop{
			Home: h,
			Log:  &out,
			Act: func(by string, _ bool) (observer.Actor, error) {
				return stubActor{by: by, rights: observer.Rights{Editor: true}}, nil
			},
			Decide: func(it observer.Item) (observer.Choice, error) {
				gotItem = it
				return observer.Choice{
					Action:   observer.ActAnswer,
					Text:     "Use spec defaults.",
					Options:  []string{"answer from spec", "decide-for-me"},
					Reason:   "Used conversation evidence.",
					Evidence: []string{it.Evidence[0]},
				}, nil
			},
		}
		if err := loop.Tick(); err != nil {
			t.Fatalf("Tick failed on corrupt profile: %v", err)
		}
		if !strings.Contains(out.String(), "unreadable") || gotItem.UserProfileFor != "" || len(gotItem.UserProfile) != 0 || len(gotItem.Evidence) == 0 {
			t.Fatalf("expected warning log and spec-only fallback: log=%q item=%+v", out.String(), gotItem)
		}
	})
}

func profileName(profile map[string]any) string {
	identity, _ := profile["identity"].(map[string]any)
	name, _ := identity["display_name"].(string)
	return name
}

type stubActor struct {
	by       string
	rights   observer.Rights
	onAnswer func(string)
}

func (a stubActor) By() string                            { return a.by }
func (a stubActor) Rights(string) (observer.Rights, bool) { return a.rights, true }
func (a stubActor) Busy(string) observer.Busy             { return observer.Busy{} }
func (a stubActor) Answer(_ string, text string) error {
	if a.onAnswer != nil {
		a.onAnswer(text)
	}
	return nil
}
func (a stubActor) DecideForMe(string) error             { return nil }
func (a stubActor) Confirm(string, string) error         { return nil }
func (a stubActor) Approve(string, string, string) error { return nil }
func (a stubActor) Retry(string, string) error           { return nil }
func (a stubActor) Build(string) error                   { return nil }
func (a stubActor) SignOff(string) error                 { return nil }
func (a stubActor) Hold(string, string) error            { return nil }
func (a stubActor) Release(string) error                 { return nil }
func (a stubActor) Command(string, bool, string) error   { return nil }
