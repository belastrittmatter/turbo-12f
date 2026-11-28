package observer

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	PromptFile = "prompts/observer.md"
	Tool       = "observer_decide"
	Timeout    = 5 * time.Minute
)

func SessionDecider(home record.Home, o readonlysession.Options) Decider {
	return func(it Item) (Choice, error) { return decide(home, o, it) }
}

func decide(home record.Home, o readonlysession.Options, it Item) (Choice, error) {
	role, err := fs.ReadFile(factory.Files, PromptFile)
	if err != nil {
		return Choice{}, err
	}
	allowed := kinds[it.Kind].actions
	var offered []map[string]any
	names := make([]string, len(allowed))
	for i, a := range allowed {
		names[i] = string(a)
		offered = append(offered, map[string]any{"action": a, "means": actions[a].means, "text": actions[a].text.String()})
	}
	payload := map[string]any{
		"kind": it.Kind, "request": it.Request, "lane": it.Lane, "question": it.Question,
		"facts": it.Facts, "actions": offered, "read": it.Evidence, "request_dir": home.RequestDir(it.Request),
	}
	if len(it.UserProfile) > 0 {
		payload["user_profile"] = it.UserProfile
		if it.UserProfilePath != "" {
			payload["user_profile_path"] = it.UserProfilePath
		}
		if it.UserProfileFor != "" {
			payload["user_profile_for"] = it.UserProfileFor
		}
	}
	ctx, err := store.Canonical(payload)
	if err != nil {
		return Choice{}, err
	}
	allowRead := slices.Clone(it.Evidence)
	if it.UserProfilePath != "" && !slices.Contains(allowRead, it.UserProfilePath) {
		allowRead = append(allowRead, it.UserProfilePath)
	}
	o.NoCommands = true
	if o.Timeout == 0 || o.Timeout > Timeout {
		o.Timeout = Timeout
	}
	var got Choice
	outcome, accepted, _, err := readonlysession.Run(readonlysession.Spec{
		Home: home, Request: it.Request, Lane: it.Lane, Worktree: home.RequestDir(it.Request), Role: "observer", Step: "decide",
		AllowRead: allowRead,
		ID:     fmt.Sprintf("%s-%d", strings.NewReplacer("/", "-", " ", "-", string(filepath.Separator), "-").Replace(string(it.Kind)+"-"+it.Source), time.Now().UnixNano()),
		Prompt: string(role) + "\n--- the item (JSON) ---\n" + string(ctx) + "\n",
		Tool:   Tool, Description: "Decide the item: the action, its text, the options you considered, the reason and the files you read. Call it once.",
		Args: schema.Object(map[string]any{
			"action":   schema.Enum(names...),
			"text":     schema.Described(schema.String(), "the text the action takes; empty when it takes none"),
			"options":  schema.Described(schema.NonEmptyArray(schema.Text()), "every option you considered, the chosen one included"),
			"reason":   schema.Described(schema.Text(), "why this option and not the others, in one or two sentences"),
			"evidence": schema.Described(schema.NonEmptyArray(schema.Text()), "full paths of the files you read for this decision"),
		}, "action", "text", "options", "reason", "evidence"),
		Check: func(args map[string]any) string {
			raw, _ := json.Marshal(args)
			var c Choice
			if err := json.Unmarshal(raw, &c); err != nil {
				return "wrong field type: " + err.Error()
			}
			if problem := Check(it, c); problem != "" {
				return problem
			}
			got = c
			return ""
		},
	}, o)
	if err != nil {
		return Choice{}, err
	}
	if !accepted {
		return Choice{}, fmt.Errorf("the session ended %s without a valid decision: %s", outcome.Status, outcome.Detail)
	}
	return got, nil
}
