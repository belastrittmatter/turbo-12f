package observer_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/observer"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

func setupObserverProfileHome(t *testing.T, opener string) (record.Home, access.Store) {
	t.Helper()
	h, err := record.Open(filepath.Join(t.TempDir(), "home"))
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(t.TempDir(), "bakery")
	if err := os.MkdirAll(filepath.Join(repo, ".t12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".t12", "product.json"), []byte(`{"name":"bakery"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Create(req, map[string]any{"title": "Reader comments", "opened_by": opener}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.Append(req, record.Event{Type: record.EvProductBound, Detail: map[string]any{"repo": repo}}); err != nil {
		t.Fatal(err)
	}
	writeConversation(t, h, map[string]any{
		"version": 1, "turns": 1,
		"messages": []map[string]any{
			{"from": "person", "text": "Header styling", "turn": 1},
			{"from": "factory", "text": "Which accent color and copy tone?", "turn": 1},
		},
	})
	acc := access.Store{Dir: filepath.Join(h.Dir, "access")}
	boot, err := acc.Bootstrap()
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := acc.Redeem(boot, op, ""); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(acc.Dir, "agent.json"), []byte(`{"harness":"omp","model":"fake/model"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := observer.WriteSetting(acc.Dir, observer.Setting{On: true, By: op, Products: []string{"bakery"}}); err != nil {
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
		link, err := acc.Invite(access.User{Email: op, Operator: true}, "bakery", author, access.Editor, access.InviteOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := acc.Redeem(link, "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := acc.SaveProfile(op, access.UserProfile{DisplayName: "OpOnly", WritingTone: "Formal"}, true); err != nil {
			t.Fatal(err)
		}
		if _, err := acc.SaveProfile(author, access.UserProfile{
			DisplayName:       "AuthorName",
			WritingTone:       "Warm concise",
			FavoriteColors:    []string{"#059669"},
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
					Kind            observer.Kind  `json:"kind"`
					UserProfilePath string         `json:"user_profile_path"`
					UserProfileFor  string         `json:"user_profile_for"`
					UserProfile     map[string]any `json:"user_profile"`
					Read            []string       `json:"read"`
				}
				if err := json.Unmarshal([]byte(strings.TrimSpace(raw)), &payload); err != nil {
					return omprpc.Outcome{Status: "error", Detail: err.Error()}
				}
				if payload.Kind != observer.Answer || payload.UserProfileFor != author || payload.UserProfilePath == "" || !slices.Contains(payload.Read, payload.UserProfilePath) {
					return omprpc.Outcome{Status: "error", Detail: "missing author profile in answer payload"}
				}
				ok, msg, _ := spec.OnCall(observer.Tool, map[string]any{
					"action":   "answer",
					"text":     "Use #059669 accent green in a warm concise tone.",
					"options":  []any{"answer using profile color and tone", "decide-for-me"},
					"reason":   "Author profile prefers #059669 and warm concise writing.",
					"evidence": []any{payload.UserProfilePath},
				})
				if !ok {
					return omprpc.Outcome{Status: "error", Detail: msg}
				}
				return omprpc.Outcome{Status: omprpc.StatusAccepted}
			},
		})

		authorProfilePath := acc.ProfilePath(author)
		var out strings.Builder
		var actedText string
		loop := &observer.Loop{
			Home:      h,
			AccessDir: acc.Dir,
			Log:       &out,
			Act: func(by string, _ bool) (observer.Actor, error) {
				return stubActor{by: by, rights: observer.Rights{Editor: true, Acceptor: true, Run: true}, onAnswer: func(s string) { actedText = s }}, nil
			},
			Decide: decider,
		}
		if err := loop.Tick(); err != nil {
			t.Fatalf("Tick failed: %v", err)
		}
		if actedText != "Use #059669 accent green in a warm concise tone." {
			t.Fatalf("acted answer = %q", actedText)
		}
		if !strings.Contains(capturedPrompt, authorProfilePath) || !strings.Contains(capturedPrompt, "#059669") || strings.Contains(capturedPrompt, "OpOnly") {
			t.Fatalf("prompt did not prefer author profile over operator profile:\n%s", capturedPrompt)
		}
	})

	t.Run("falls back to operator profile when opener has none", func(t *testing.T) {
		t.Parallel()
		h, acc := setupObserverProfileHome(t, "person:author@example.com")
		if _, err := acc.SaveProfile(op, access.UserProfile{DisplayName: "FallbackOp", WritingTone: "Playful"}, true); err != nil {
			t.Fatal(err)
		}

		var gotItem observer.Item
		loop := &observer.Loop{
			Home:      h,
			AccessDir: acc.Dir,
			Act: func(by string, _ bool) (observer.Actor, error) {
				return stubActor{by: by, rights: observer.Rights{Editor: true}}, nil
			},
			Decide: func(it observer.Item) (observer.Choice, error) {
				gotItem = it
				return observer.Choice{
					Action:   observer.ActAnswer,
					Text:     "Playful copy",
					Options:  []string{"answer playful", "decide-for-me"},
					Reason:   "Fallback operator profile prefers Playful tone.",
					Evidence: []string{it.UserProfilePath},
				}, nil
			},
		}
		if err := loop.Tick(); err != nil {
			t.Fatal(err)
		}
		if gotItem.Kind != observer.Answer || gotItem.UserProfileFor != op || gotItem.UserProfilePath != acc.ProfilePath(op) {
			t.Fatalf("fallback profile = kind:%q for:%q path:%q, want answer/%q", gotItem.Kind, gotItem.UserProfileFor, gotItem.UserProfilePath, op)
		}
	})

	t.Run("corrupt profile file logs warning and degrades safely without crashing", func(t *testing.T) {
		t.Parallel()
		h, acc := setupObserverProfileHome(t, "")
		p := acc.ProfilePath(op)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("{corrupt json"), 0o600); err != nil {
			t.Fatal(err)
		}

		var out strings.Builder
		var gotItem observer.Item
		loop := &observer.Loop{
			Home:      h,
			AccessDir: acc.Dir,
			Log:       &out,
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
		if !strings.Contains(out.String(), "unreadable") || gotItem.UserProfilePath != "" || len(gotItem.Evidence) == 0 {
			t.Fatalf("expected warning log and spec-only fallback: log=%q item=%+v", out.String(), gotItem)
		}
	})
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
