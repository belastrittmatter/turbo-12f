package contextcreator_test

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/tests/support/ccfake"
)

func turnArgs(extra map[string]any) map[string]any {
	args := map[string]any{"move": "mirror", "message": "So a rep ticks chats. Right?", "stage": "shape"}
	for k, v := range extra {
		if v == nil {
			delete(args, k)
		} else {
			args[k] = v
		}
	}
	return args
}

// tctx is what a call is judged against: three turns in, a map with one said bullet, one open must-settle gap,
// and a person who has said two things.
func tctx(mod func(*contextcreator.TurnContext)) contextcreator.TurnContext {
	c := contextcreator.TurnContext{TurnsLeft: 5, FirstRun: true, Turns: 3,
		Bullets: []contextcreator.Bullet{{ID: "b1", Section: "Actors", Text: "A rep.", Tag: "said", Quote: "Reps want", Turn: 0},
			{ID: "b2", Section: "Rules", Text: "Drop.", Tag: "assumed"}}, BulletSeq: 2,
		Gaps:         []contextcreator.Gap{{ID: "g1", Text: "Drop waiting messages?", Tier: "must-settle", Status: "open"}},
		GapSeq:       1,
		Said:         map[int][]string{0: {"Reps want to untick chats, so they stop reaching the CRM"}, 2: {"Yes,   DROP them\nand work offline"}},
		AnsweredMove: "mirror"}
	if mod != nil {
		mod(&c)
	}
	return c
}

func acceptArgs() map[string]any {
	return turnArgs(map[string]any{"move": "confirm", "stage": "confirm", "confirm_accepted": true})
}

func TestATurnCallIsRefusedForEverythingThatIsWrongWithIt(t *testing.T) {
	t.Parallel()
	good := ccfake.Folder(true, false)
	accepted := func(c *contextcreator.TurnContext) { c.AnsweredMove = "confirm"; c.Gaps = nil }
	add := func(b map[string]any) map[string]any {
		return turnArgs(map[string]any{"map_delta": map[string]any{"add": []any{b}}})
	}
	for name, c := range map[string]struct {
		args      map[string]any
		mod       func(*contextcreator.TurnContext)
		wantError string
	}{
		"unknown move":             {turnArgs(map[string]any{"move": "show"}), nil, `move: "show" is not one of: capture, mirror, ask, confirm`},
		"no move":                  {turnArgs(map[string]any{"move": nil}), nil, "move: is required"},
		"empty message":            {turnArgs(map[string]any{"message": ""}), nil, "message: must not be empty"},
		"blank message":            {turnArgs(map[string]any{"message": "  \n"}), nil, "message is empty"},
		"no message":               {turnArgs(map[string]any{"message": nil}), nil, "message: is required"},
		"no stage":                 {turnArgs(map[string]any{"stage": nil}), nil, "stage: is required"},
		"unknown stage":            {turnArgs(map[string]any{"stage": "finish"}), nil, `stage: "finish" is not one of: explore, shape, specify, confirm`},
		"done is not a property":   {turnArgs(map[string]any{"done": true}), nil, "done: is not a property of this call"},
		"change is not a property": {turnArgs(map[string]any{"change": map[string]any{"files": good}}), nil, "change: is not a property of this call"},
		"unknown bullet section": {add(map[string]any{"section": "Colours", "text": "x", "tag": "open"}), nil,
			"map_delta.add[0].section"},
		"unknown tag":           {add(map[string]any{"section": "Rules", "text": "x", "tag": "guessed"}), nil, "map_delta.add[0].tag"},
		"said without a quote":  {add(map[string]any{"section": "Rules", "text": "x", "tag": "said"}), nil, "needs quote (the person's own words) and turn"},
		"said without a turn":   {add(map[string]any{"section": "Rules", "text": "x", "tag": "said", "quote": "drop them"}), nil, "needs quote (the person's own words) and turn"},
		"said, not said":        {add(map[string]any{"section": "Rules", "text": "x", "tag": "said", "quote": "never send photos", "turn": 2}), nil, `the quote "never send photos" is not in what the person said in turn 2`},
		"said in a future turn": {add(map[string]any{"section": "Rules", "text": "x", "tag": "said", "quote": "drop them", "turn": 9}), nil, "turn 9 has not happened"},
		"update of no bullet":   {turnArgs(map[string]any{"map_delta": map[string]any{"update": []any{map[string]any{"id": "b9", "text": "x"}}}}), nil, `there is no bullet "b9"`},
		"update to said, no turn": {turnArgs(map[string]any{"map_delta": map[string]any{"update": []any{map[string]any{"id": "b2", "tag": "said", "quote": "drop them"}}}}), nil,
			"needs quote (the person's own words) and turn"},
		"update to a blank text": {turnArgs(map[string]any{"map_delta": map[string]any{"update": []any{map[string]any{"id": "b2", "text": "  "}}}}), nil, "text is blank"},
		"gap with a blank text":  {turnArgs(map[string]any{"gaps": []any{map[string]any{"id": "g1", "text": "\n "}}}), nil, "text is blank"},
		"remove of no bullet":    {turnArgs(map[string]any{"map_delta": map[string]any{"remove": []any{"b7"}}}), nil, `there is no bullet "b7"`},
		"new gap with no tier":   {turnArgs(map[string]any{"gaps": []any{map[string]any{"text": "x"}}}), nil, "a new gap (no id) needs text and tier"},
		"gap of no id":           {turnArgs(map[string]any{"gaps": []any{map[string]any{"id": "g9", "status": "settled"}}}), nil, `there is no gap "g9"`},
		"default tier without a default": {turnArgs(map[string]any{"gaps": []any{map[string]any{"text": "x", "tier": "default-offered"}}}), nil,
			"carries the default"},
		"confirm while a must-settle gap is open":  {turnArgs(map[string]any{"move": "confirm"}), nil, "no confirm while a must-settle gap is open: g1 (Drop waiting messages?)"},
		"accepted when the last move was a mirror": {acceptArgs(), func(c *contextcreator.TurnContext) { c.Gaps = nil }, "the move they answered is mirror"},
		"accepted without a confirm move":          {turnArgs(map[string]any{"move": "ask", "confirm_accepted": true}), accepted, "has the move confirm"},
	} {
		_, err := contextcreator.CheckTurn(c.args, tctx(c.mod))
		if err == nil || !strings.Contains(err.Error(), c.wantError) {
			t.Errorf("%s: %v, want %q", name, err, c.wantError)
		}
	}
	// A call refused for everything at once names every reason once.
	_, err := contextcreator.CheckTurn(turnArgs(map[string]any{"move": "confirm", "map_delta": map[string]any{"remove": []any{"b7"}}, "confirm_accepted": true}), tctx(nil))
	if err == nil || !strings.Contains(err.Error(), `there is no bullet "b7"`) || !strings.Contains(err.Error(), "no confirm while a must-settle gap is open") ||
		!strings.Contains(err.Error(), "the move they answered is mirror") {
		t.Errorf("several reasons: %v", err)
	}
}

func TestAGoodTurnCallIsAccepted(t *testing.T) {
	t.Parallel()
	r, err := contextcreator.CheckTurn(turnArgs(nil), tctx(nil))
	if err != nil || r.Move != "mirror" || r.Stage != "shape" || r.Handover {
		t.Errorf("a mirror: %+v %v", r, err)
	}
	accepted := func(c *contextcreator.TurnContext) { c.AnsweredMove = "confirm"; c.Gaps = nil }
	r, err = contextcreator.CheckTurn(acceptArgs(), tctx(accepted))
	if err != nil || !r.Handover || !r.ConfirmAccepted {
		t.Errorf("an accepted confirm: %+v %v", r, err)
	}
	// With no turns left the factory hands over what it has: no accepted confirm is needed, and a confirm move is
	// not held back by an open gap (there is no turn left to settle it).
	last := tctx(func(c *contextcreator.TurnContext) { c.TurnsLeft = 0 })
	r, err = contextcreator.CheckTurn(turnArgs(map[string]any{"move": "confirm", "message": "Goodbye."}), last)
	if err != nil || !r.Handover || r.ConfirmAccepted {
		t.Errorf("the last turn: %+v %v", r, err)
	}
	// A confirm is allowed once its gap is settled in the same call.
	r, err = contextcreator.CheckTurn(turnArgs(map[string]any{"move": "confirm", "stage": "confirm",
		"gaps": []any{map[string]any{"id": "g1", "status": "settled", "resolution": "dropped"}}}), tctx(nil))
	if err != nil || r.Move != "confirm" || r.Handover {
		t.Errorf("confirm after settling the gap: %+v %v", r, err)
	}
}

func TestTheSpecWritersFolderIsCheckedByGatesOneToThreeAndMapMdIsTheFactorys(t *testing.T) {
	t.Parallel()
	mapMD := contextcreator.MapMarkdown([]contextcreator.Bullet{{ID: "b1", Section: "Actors", Text: "A rep.", Tag: "said", Quote: "q"}})
	files := func(skip ...string) []any {
		var out []any
		for _, f := range ccfake.Folder(true, false) {
			if !slices.Contains(skip, f.(map[string]any)["path"].(string)) {
				out = append(out, f)
			}
		}
		return out
	}
	// map.md the writer sends is replaced by the factory's.
	args := map[string]any{"files": append(files("map.md"), map[string]any{"path": "map.md", "content": "invented"})}
	r, err := contextcreator.CheckChange(args, true, mapMD)
	if err != nil || !r.Gates.Passed() || len(r.Files) != 6 {
		t.Fatalf("a good folder: %+v %v", r, err)
	}
	for _, f := range r.Files {
		if f.Path == "map.md" && f.Content != mapMD {
			t.Errorf("map.md is %q", f.Content)
		}
	}
	// A folder that fails gates 1 to 3 lists every failure, one per line, and the same failures are structured.
	_, err = contextcreator.CheckChange(map[string]any{"files": files("proposal.md", "decisions.md", "map.md")}, true, mapMD)
	if err == nil || !strings.Contains(err.Error(), "- gate 2: required file proposal.md is missing\n- gate 2: required file decisions.md is missing") ||
		!strings.Contains(err.Error(), "call change again with the whole folder") {
		t.Errorf("failures:\n%v", err)
	}
	var refused *contextcreator.CallError
	if !errors.As(err, &refused) || !refused.GateRefused || len(refused.Errors) != 2 ||
		refused.Errors[0] != (contextcreator.GateError{Gate: "2", Rule: "required-file", Path: "proposal.md", Message: "required file proposal.md is missing"}) {
		t.Errorf("structured errors: %+v", refused)
	}
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"no files":         {map[string]any{"files": []any{}}, "files: must have at least 1 item(s)"},
		"file of no body":  {map[string]any{"files": []any{map[string]any{"path": "a.md"}}}, "files[0].content: is required"},
		"unsafe path":      {map[string]any{"files": []any{map[string]any{"path": "../x", "content": "x"}}}, "stay inside the folder"},
		"unknown property": {map[string]any{"files": files(), "done": true}, "done: is not a property of this call"},
	} {
		if _, err := contextcreator.CheckChange(c.args, true, mapMD); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", name, err, c.want)
		}
	}
	if _, err := contextcreator.CheckChange(map[string]any{"files": files("project.md")}, false, mapMD); err != nil {
		t.Errorf("no project frame needed after a first run: %v", err)
	}
}

func TestACallChangesTheMapAndTheGapsAndTheResultIsWhatTheStateKeeps(t *testing.T) {
	t.Parallel()
	r, err := contextcreator.CheckTurn(turnArgs(map[string]any{
		"map_delta": map[string]any{
			"add": []any{
				// Case and white space do not matter to the quote check; the quote may come from any of the person's words.
				map[string]any{"section": "Rules", "text": "Waiting messages are dropped.", "tag": "said", "quote": "drop THEM and work   offline", "turn": 2},
				map[string]any{"section": "Data", "text": "Counts are kept.", "tag": "assumed", "quote": "ignored for a tag that is not said", "turn": 7},
				map[string]any{"section": "Actors", "text": "From the brief.", "tag": "said", "quote": "they stop reaching the crm", "turn": 0},
			},
			"update": []any{map[string]any{"id": "b2", "text": "Drop, and count.", "tag": "accepted"},
				map[string]any{"id": "b1", "quote": "reps want to untick chats"}},
			"remove": []any{},
		},
		"gaps": []any{
			map[string]any{"text": "How long are counts kept?", "tier": "default-offered", "default": "a week"},
			map[string]any{"id": "g1", "status": "settled", "resolution": "the person said yes"},
		},
	}), tctx(nil))
	if err != nil {
		t.Fatal(err)
	}
	if r.MapSeq != 5 || len(r.Map) != 5 || r.Map[2].ID != "b3" || r.Map[3].ID != "b4" || r.Map[3].Quote != "" || r.Map[3].Turn != 0 ||
		r.Map[1].Text != "Drop, and count." || r.Map[1].Tag != "accepted" || r.Map[0].Quote != "reps want to untick chats" {
		t.Errorf("map %+v", r.Map)
	}
	if r.GapSeq != 2 || len(r.GapList) != 2 || r.GapList[0].Status != "settled" || r.GapList[0].Resolution != "the person said yes" ||
		r.GapList[1].ID != "g2" || r.GapList[1].Status != "open" || r.GapList[1].Default != "a week" {
		t.Errorf("gaps %+v", r.GapList)
	}
	r, err = contextcreator.CheckTurn(turnArgs(map[string]any{"map_delta": map[string]any{"remove": []any{"b1"}}}), tctx(nil))
	if err != nil || len(r.Map) != 1 || r.Map[0].ID != "b2" || r.MapSeq != 2 {
		t.Errorf("remove: %+v %v", r, err)
	}
}

func TestARefusedHandOverIsRepairedInTheSameSession(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{model: ccfake.Options{BadFirst: true}})
	var mu sync.Mutex
	var outcomes []omprpc.Outcome
	inner := g.S.inner
	g.S.inner = func(spec omprpc.Spec) omprpc.Outcome {
		out := inner(spec)
		mu.Lock()
		outcomes = append(outcomes, out)
		mu.Unlock()
		return out
	}
	id := g.start()
	g.toReady(id)

	st := g.state(id)
	if st.Status != contextcreator.StatusReady || st.Turns != 5 || st.RetryTokensLeft != 3 {
		t.Fatalf("state %+v", st)
	}
	// Five turn sessions and one spec-writer session: it was refused once (decisions.md missing) and repaired in place.
	if n := len(g.S.of("-turn")); n != 5 {
		t.Fatalf("%d turn sessions, want 5", n)
	}
	if n := len(g.S.of("-spec-writer")); n != 1 {
		t.Fatalf("%d spec-writer sessions, want 1", n)
	}
	var spec omprpc.Outcome
	for _, o := range outcomes {
		if len(o.Calls) > 0 && o.Calls[0].Tool == "change" {
			spec = o
		}
	}
	if spec.Status != omprpc.StatusAccepted || len(spec.Calls) != 2 || spec.Calls[0].OK || !spec.Calls[1].OK ||
		!strings.Contains(spec.Calls[0].Message, "gate 2: required file decisions.md is missing") {
		t.Errorf("the spec-writer session: %+v", spec)
	}
}

func TestTheSessionIsToldWhyACallWasRefused(t *testing.T) {
	t.Parallel()
	var refusals []string
	var attempts int
	g := newRig(t, rigOptions{decide: func(prompt, toolError string) ccfake.Step {
		if ccfake.KindOf(prompt) != ccfake.KindCreator {
			return ccfake.Decide(prompt, toolError, ccfake.Options{})
		}
		attempts++
		if toolError != "" {
			refusals = append(refusals, toolError)
		}
		switch attempts {
		case 1:
			return ccfake.Step{Tool: "contact_person", Args: map[string]any{"move": "show", "message": "x", "stage": "explore"}}
		case 2:
			return ccfake.Step{Tool: "other", Args: map[string]any{}}
		case 3:
			return ccfake.Step{Tool: "contact_person", Args: map[string]any{"move": "capture", "message": "", "stage": "explore"}}
		}
		return ccfake.Step{Tool: "contact_person", Args: map[string]any{"move": "capture", "message": "Thanks, tell me more.", "stage": "explore"}}
	}})
	g.start()
	if len(refusals) != 3 || !strings.Contains(refusals[0], `move: "show" is not one of`) || !strings.Contains(refusals[1], `unknown tool "other"`) ||
		!strings.Contains(refusals[2], "message: must not be empty") {
		t.Errorf("refusals: %q", refusals)
	}
	if !strings.Contains(g.Out.String(), "Thanks, tell me more.") {
		t.Errorf("output:\n%s", g.Out)
	}
}

func TestACallThatBreaksARuleOfTheCodeIsRefusedInTheSessionAndTheStateIsUntouched(t *testing.T) {
	t.Parallel()
	var refusals []string
	attempts := 0
	g := newRig(t, rigOptions{decide: func(prompt, toolError string) ccfake.Step {
		if ccfake.KindOf(prompt) != ccfake.KindCreator {
			return ccfake.Decide(prompt, toolError, ccfake.Options{})
		}
		attempts++
		if toolError != "" {
			refusals = append(refusals, toolError)
		}
		bullet := map[string]any{"section": "Rules", "text": "Photos are never sent.", "tag": "said", "quote": "no photos ever", "turn": 0}
		switch attempts {
		case 1:
			// The person never said this: refused, and nothing of the call is kept.
			return ccfake.Step{Tool: "contact_person", Args: map[string]any{"move": "mirror", "message": "So no photos?", "stage": "shape",
				"map_delta": map[string]any{"add": []any{bullet}}, "gaps": []any{map[string]any{"text": "Photos?", "tier": "must-settle"}}}}
		case 2:
			// A confirm with a must-settle gap open.
			return ccfake.Step{Tool: "contact_person", Args: map[string]any{"move": "confirm", "message": "Hand over?", "stage": "confirm",
				"gaps": []any{map[string]any{"text": "Photos?", "tier": "must-settle"}}}}
		}
		bullet["quote"] = "Reps want to untick chats"
		return ccfake.Step{Tool: "contact_person", Args: map[string]any{"move": "capture", "message": "Thanks.", "stage": "explore",
			"map_delta": map[string]any{"add": []any{bullet}}}}
	}})
	id := g.start()
	if len(refusals) != 2 || !strings.Contains(refusals[0], `the quote "no photos ever" is not in what the person said in turn 0`) ||
		!strings.Contains(refusals[1], "no confirm while a must-settle gap is open: g1 (Photos?)") {
		t.Fatalf("refusals: %q", refusals)
	}
	st := g.state(id)
	// Only the accepted call is in the state: one bullet, and the gaps of the refused calls are gone.
	if len(st.Map) != 1 || st.Map[0].ID != "b1" || st.Map[0].Quote != "Reps want to untick chats" || len(st.Gaps) != 0 || st.Stage != "explore" || len(st.Errors) != 0 {
		t.Errorf("state: map %+v gaps %+v stage %q errors %+v", st.Map, st.Gaps, st.Stage, st.Errors)
	}
}

func TestBuilderAndComparisonAnswersAreChecked(t *testing.T) {
	t.Parallel()
	ids := []string{"R1", "R2"}
	test := map[string]any{"name": "n", "given": "g", "when": "w", "then": "t"}
	req := func(id string, tests ...any) map[string]any { return map[string]any{"requirement": id, "tests": tests} }
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"missing":     {map[string]any{}, "requirements: is required"},
		"one missing": {map[string]any{"requirements": []any{req("R1", test)}}, "R2 is missing"},
		"unknown":     {map[string]any{"requirements": []any{req("R1", test), req("R2", test), req("R3", test)}}, `unknown id "R3"`},
		"twice":       {map[string]any{"requirements": []any{req("R1", test), req("R1", test), req("R2", test)}}, "R1 appears 2 times"},
		"no tests":    {map[string]any{"requirements": []any{req("R1"), req("R2", test)}}, "requirement R1 has no tests"},
		"no then":     {map[string]any{"requirements": []any{req("R1", map[string]any{"name": "n", "given": "g", "when": "w", "then": " "}), req("R2", test)}}, "needs a name, a when and a then"},
		"wrong type":  {map[string]any{"requirements": "all"}, "requirements: must be an array, not a string"},
	} {
		if _, err := contextcreator.CheckBuilder(c.args, ids); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("builder %s: %v, want %q", name, err, c.want)
		}
	}
	if got, err := contextcreator.CheckBuilder(map[string]any{"requirements": []any{req("R2", test), req("R1", test)}}, ids); err != nil || len(got) != 2 {
		t.Errorf("good builder answer: %v %v", got, err)
	}
	verdict := func(id, v, reason string) map[string]any {
		return map[string]any{"requirement": id, "verdict": v, "reason": reason}
	}
	for name, c := range map[string]struct {
		args map[string]any
		want string
	}{
		"missing":     {map[string]any{}, "requirements: is required"},
		"one missing": {map[string]any{"requirements": []any{verdict("R1", "agree", "same")}}, "R2 is missing"},
		"bad verdict": {map[string]any{"requirements": []any{verdict("R1", "maybe", "x"), verdict("R2", "agree", "x")}}, `requirements[0].verdict: "maybe" is not one of: agree, disagree`},
		"no reason":   {map[string]any{"requirements": []any{verdict("R1", "agree", " "), verdict("R2", "agree", "x")}}, "give a reason"},
	} {
		if _, err := contextcreator.CheckVerdicts(c.args, ids); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("verdicts %s: %v, want %q", name, err, c.want)
		}
	}
	if got, err := contextcreator.CheckVerdicts(map[string]any{"requirements": []any{verdict("R1", "agree", "same"), verdict("R2", "disagree", "differ")}}, ids); err != nil || got[1].Verdict != "disagree" {
		t.Errorf("good verdicts: %v %v", got, err)
	}
}

func TestGateFourGivesBuildersOnlyTheFolderAndTheLivingSpecs(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{files: map[string]string{
		"chatbridge/specs/project.md":        "## Goal\nx\n",
		"chatbridge/specs/outbox/spec.md":    "# outbox\n\n## Requirements\n\n### Requirement: Existing outbox rule\nThe app SHALL x.\n",
		"chatbridge/specs/sinks/crm/spec.md": "# sinks/crm\n\n## Requirements\n\n### Requirement: Nested rule\nThe app SHALL y.\n",
		"chatbridge/specs/outbox/notes.md":   "not a spec\n",
		"factory/specs/outbox/spec.md":       "# another project\n",
	}})
	id := g.start()
	for _, a := range []string{"one", "two", "three", "four"} {
		g.reply(id, a)
	}
	st := g.state(id)
	if st.FirstRun || st.Gates == nil || st.Gates.Gate4 != "agree" {
		t.Fatalf("state: %+v %+v", st, st.Gates)
	}
	first := g.S.of("-turn")[0].Prompt
	for _, want := range []string{"<first_run>false</first_run>", "- project.md (", "- living-specs/outbox/spec.md (", ": outbox\n",
		"- living-specs/sinks/crm/spec.md ("} {
		if !strings.Contains(first, want) {
			t.Errorf("the Context creator's input lacks %q:\n%s", want, first)
		}
	}
	for _, bad := range []string{"not a spec", "another project", "Existing outbox rule", "## Goal\nx"} {
		if strings.Contains(first, bad) {
			t.Errorf("the Context creator's input has %q", bad)
		}
	}
	builders := g.S.of("-builder")
	if len(builders) != 2 {
		t.Fatalf("%d builder sessions", len(builders))
	}
	for _, b := range builders {
		argv := strings.Join(b.Argv, " ")
		if !strings.Contains(argv, "--no-tools") || b.HostTools[0]["name"] != "tests" {
			t.Errorf("builder argv %s tools %v", argv, b.HostTools)
		}
		for _, want := range []string{"=== proposal.md ===", "=== specs/outbox/spec.md ===", "R1: specs/chat-picker/spec.md :: ADDED :: Unticking a chat stops new messages",
			"=== living-specs/outbox/spec.md ===", "Existing outbox rule"} {
			if !strings.Contains(b.Prompt, want) {
				t.Errorf("builder input lacks %q:\n%s", want, b.Prompt)
			}
		}
		for _, secret := range []string{"Reps want to untick chats", "[turn ", "<transcript>", "CONTEXT CREATOR", "four"} {
			if strings.Contains(b.Prompt, secret) {
				t.Errorf("builder input has %q: it must not see the conversation", secret)
			}
		}
		system := read(t, "", b.Argv[indexOf(b.Argv, "--system-prompt")+1])
		if !strings.Contains(system, "You are a test writer") {
			t.Errorf("builder system prompt:\n%.200s", system)
		}
	}
	cmp := g.S.of("-comparison")
	if len(cmp) != 1 || cmp[0].HostTools[0]["name"] != "verdicts" || !strings.Contains(cmp[0].Prompt, "=== writer 1 ===") ||
		!strings.Contains(cmp[0].Prompt, "=== writer 2 ===") || strings.Contains(cmp[0].Prompt, "[turn ") {
		t.Errorf("comparison: %+v", cmp)
	}
}

func TestASaidQuoteIsCheckedInTheTurnItClaimsAndOnWordBoundaries(t *testing.T) {
	t.Parallel()
	said := func(c *contextcreator.TurnContext) {
		c.Said = map[int][]string{0: {"Reps want to untick chats"}, 1: {"I don't know"}, 2: {"No photos, ever. Yes to the rest."}}
	}
	check := func(quote string, turn int) error {
		args := turnArgs(map[string]any{"map_delta": map[string]any{"add": []any{
			map[string]any{"section": "Rules", "text": "x", "tag": "said", "quote": quote, "turn": turn}}}})
		_, err := contextcreator.CheckTurn(args, tctx(said))
		return err
	}
	for name, c := range map[string]struct {
		quote string
		turn  int
		ok    bool
	}{
		"the turn it was said in":     {"no photos, ever", 2, true},
		"inside a word":               {"no", 1, false},
		"a word of that turn":         {"know", 1, true},
		"a word on its boundaries":    {"yes to the rest", 2, true},
		"said in another turn":        {"no photos", 1, false},
		"said later than it claims":   {"no photos", 0, false},
		"the brief is turn 0":         {"reps want to untick", 0, true},
		"a part of a word at the end": {"photos, eve", 2, false},
	} {
		if err := check(c.quote, c.turn); (err == nil) != c.ok {
			t.Errorf("%s: quote %q in turn %d: %v", name, c.quote, c.turn, err)
		}
	}
}

func TestACallThatBreaksTheSchemaIsRefusedWithEveryViolationAtOnce(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	var seen []string
	g.S.inner = func(spec omprpcSpec) omprpcOutcome {
		ok, message, final := spec.OnCall("contact_person", map[string]any{"move": "show", "message": "", "done": "no", "wrong": true,
			"change": map[string]any{"files": []any{map[string]any{"path": "a"}}}, "confirm_accepted": "yes"})
		seen = append(seen, message)
		if ok || final {
			t.Errorf("accepted: %v %v", ok, final)
		}
		return omprpcOutcome{Status: "rejected", Detail: message}
	}
	_, _ = g.engine().Start(startArgs(g))
	if len(seen) != 1 {
		t.Fatalf("calls %q", seen)
	}
	for _, want := range []string{"schema of contact_person (v5)", `- move: "show" is not one of: capture, mirror, ask, confirm`, "- message: must not be empty", "- done: is not a property of this call",
		"- wrong: is not a property of this call", "- change: is not a property of this call", "- confirm_accepted: must be true or false, not a string", "- stage: is required"} {
		if !strings.Contains(seen[0], want) {
			t.Errorf("the refusal lacks %q:\n%s", want, seen[0])
		}
	}
}
