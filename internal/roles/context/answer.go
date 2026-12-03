package rolecontext

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/integrations"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

const ToolName = "context_turn"

const maxQuestions = 8

var (
	mustHaveSchema = schema.Object(map[string]any{
		"text":  schema.Described(schema.Text(), "a short summary of what the person gave"),
		"quote": schema.Described(schema.Text(), "the person's own words, copied exactly from what they said"),
	}, "text", "quote")

	scenarioSchema = schema.Object(map[string]any{
		"id":    schema.Described(schema.Text(), "<PREFIX>-SC-NNN"),
		"name":  schema.Text(),
		"given": schema.NonEmptyArray(schema.Text()),
		"when":  schema.NonEmptyArray(schema.Text()),
		"then":  schema.NonEmptyArray(schema.Text()),
		"readonly": schema.Described(schema.Bool(),
			"true only when the scenario neither signs in nor writes anything (it only reads pages), so it may also run against the live site"),
		"error": schema.Described(schema.Bool(), "true when the scenario is what the person sees when something goes wrong: a wrong input, a missing thing, a refusal"),
	}, "id", "name", "given", "when", "then")

	requirementSchema = schema.Object(map[string]any{
		"id":       schema.Described(schema.Text(), "<PREFIX>-REQ-NNN"),
		"title":    schema.Text(),
		"text":     schema.Described(schema.Text(), "one sentence with SHALL"),
		"priority": schema.Enum("must", "should", "could"),
		"source":   schema.Enum("said", "accepted", "decided for you"),
		"decision": schema.Described(schema.String(), "for source decided for you: the catalogue entry's id"),
		"turn":     schema.Described(schema.Int(1), "for source said: the turn in which the person said it"),
		"keeps": schema.Described(schema.Bool(),
			"true only on a change to an existing project, when the requirement guards behavior the project already has (the change must not break it); its scenarios pass before the change"),
		"scenarios": schema.Array(scenarioSchema, 0),
	}, "id", "title", "text", "priority", "source", "scenarios")

	capabilitySchema = schema.Object(map[string]any{
		"name":         schema.Described(schema.Text(), "lower-case words joined by dashes"),
		"story":        schema.Described(schema.Text(), "As a <user>, I want <goal>, so that <reason>."),
		"type":         schema.Described(schema.Enum(spec.TaskTypes...), "feature: new; change: changes what exists; bug: something that works wrongly; security; devops"),
		"severity":     schema.Described(schema.Enum(spec.Severities...), "bugs only: sev-1 blocks the main use or loses data; sev-2 breaks a major feature with a workaround; sev-3 anything else"),
		"depends_on":   schema.Described(schema.Array(schema.Text(), 0), "names of capabilities of this change that must be built first; list only real prerequisites so independent capabilities run at the same time, with no cycles"),
		"requirements": schema.NonEmptyArray(requirementSchema),
	}, "name", "story", "type", "requirements")

	integrationSchema = schema.Object(map[string]any{
		"provider":      schema.Described(schema.Pattern(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`), "google, github, linkedin, slack, stripe or rest-api; any other service by its own lower-case name"),
		"name":          schema.Described(schema.String(), "the name the person knows it by, such as Google"),
		"use":           schema.Described(schema.Text(), "one plain line: what the project uses it for"),
		"auth":          schema.Described(schema.Enum(integrations.AuthNames()...), "oauth_app: the project signs people in or acts for them through the provider's app; api_key: the project calls the provider with its own key or token; webhook_secret: the provider calls the project and the project checks a signing secret"),
		"env_vars":      schema.Described(schema.NonEmptyArray(schema.Text()), "upper-case names of the environment variables the code reads, such as GOOGLE_CLIENT_ID and GOOGLE_CLIENT_SECRET"),
		"callback_path": schema.Described(schema.String(), "only when the provider needs a callback or webhook address: the path on the project's own site; leave out to use the default /api/auth/<provider>/callback (oauth_app) or /api/webhooks/<provider> (webhook_secret)"),
	}, "provider", "use", "auth", "env_vars")
	changeSchema = schema.Object(map[string]any{
		"id":           schema.Described(schema.Text(), "lower-case words joined by dashes; keep the earlier draft's id"),
		"title":        schema.Text(),
		"project":      schema.Described(schema.String(), "the project's name"),
		"why":          schema.Described(schema.Text(), "one or two plain sentences"),
		"capabilities": schema.NonEmptyArray(capabilitySchema),
		"glossary": schema.NonEmptyArray(schema.Object(map[string]any{
			"term": schema.Text(), "meaning": schema.Text(),
			"screen": schema.Described(schema.Pattern(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`), "only for a page or form a person sees: its id"),
		}, "term", "meaning")),
		"design": schema.Described(schema.String(), "once look is given: the style, colors in hex with their roles, font, base text size, rounding, one line per screen id; plus technical choices that matter"),
		"integrations": schema.Described(schema.Array(integrationSchema, integrations.MaxIntegrations),
			"every third-party service the project connects to (sign-in with Google, GitHub, LinkedIn; Slack; Stripe; a REST API or webhook): one entry per provider, with the environment variables the code will read; leave out when the project connects to nothing"),
	}, "id", "title", "why", "capabilities", "glossary")
)

func argsSchema() schema.S {
	return schema.Object(map[string]any{
		"message": schema.Described(schema.Text(), "exactly what the person sees next"),
		"must_haves": schema.Described(schema.Object(map[string]any{
			"goal": mustHaveSchema, "users": mustHaveSchema, "pages": mustHaveSchema, "core_journey": mustHaveSchema,
			"look": mustHaveSchema, "out_of_scope": mustHaveSchema,
		}), "the whole current state: every must-have the person has given so far"),
		"refused": schema.Array(schema.Enum(spec.MustHaveKeys...), 0),
		"questions": schema.Described(schema.Array(questionSchema, maxQuestions),
			"this round's batch of questions, in the order the person answers them: one per must-have still missing and one per open_point their words leave open, up to eight; the person sees them one at a time and sends all the answers together; several may ask about pages or look, one per page"),
		"defaults_used": schema.Described(schema.Array(schema.Text(), 0), "ids of the catalogue entries used"),
		"change":        changeSchema,
		"project_type":  schema.Described(schema.Enum(project.ProjectTypes...), "a new project only, on its first turn: the kind of project that fits the request"),
		"mock_ui": schema.Described(mockUISchema,
			"the picture of the project the person approves before building: pick the template that fits their request, give it its own palette and the words each page shows; send it every turn once pages and look are known, and send a new one whenever the person pins change requests, asks to edit the mock/layout/colors, or shares a reference image"),
	}, "message", "must_haves", "questions", "defaults_used", "change")
}

const OpenPoint = "open_point"

var questionOptionSchema = schema.Object(map[string]any{
	"label":       schema.Text(),
	"value":       schema.String(),
	"description": schema.String(),
	"recommended": schema.Bool(),
	"colors":      schema.Array(schema.String(), 6),
}, "label")

var questionSchema = schema.Object(map[string]any{
	"must_have":    schema.Described(schema.Enum(append(slices.Clone(spec.MustHaveKeys), OpenPoint)...), "the must-have the question fills, or open_point"),
	"text":         schema.Text(),
	"recommended":  schema.Described(schema.String(), "the answer itself, as the plan would say it (never starting with Yes or No); the person takes it by saying yes; required for an open_point"),
	"kind":         schema.Described(schema.Enum("single_choice", "multi_select", "style_palette", "yes_no", "text"), "how the UI should render this question for easy interaction"),
	"options":      schema.Described(schema.Array(questionOptionSchema, 6), "3 to 4 clickable answer suggestions for the user"),
	"allow_custom": schema.Described(schema.Bool(), "true (the default) lets the person type their own answer next to the options; false only when the options are the whole answer space"),
}, "must_have", "text")

const ToolDescription = "Hand back this turn's answer: what the person sees (message), the must-haves they have given (each with their own words as the quote), " +
	"the ones they refused, this round's questions about the must-haves still missing and the open points their words leave open (each with a recommended answer), the catalogue entries you used, and the draft change. Call it exactly once. " +
	"The factory refuses the call, saying why, when it breaks a rule."

type sessionKind struct {
	prompt, skills, tool, description string
	args                              schema.S
	rejections                        int
}

func turnSession() sessionKind {
	return sessionKind{prompt: PromptFile, skills: "context-creator", tool: ToolName, description: ToolDescription, args: argsSchema()}
}

func (k sessionKind) hostTool() map[string]any {
	return map[string]any{"name": k.tool, "label": k.tool, "description": k.description, "parameters": k.args}
}

func (k sessionKind) agySchema() schema.S {
	return schema.Object(map[string]any{
		"tool": schema.Enum(k.tool),
		"args": k.args,
	}, "tool", "args")
}

type askedQuestion struct {
	MustHave    string           `json:"must_have"`
	Text        string           `json:"text"`
	Recommended string           `json:"recommended"`
	Kind        string           `json:"kind"`
	Options     []QuestionOption `json:"options"`
	AllowCustom *bool            `json:"allow_custom"`
}

type draftChange struct {
	ID           string                     `json:"id"`
	Title        string                     `json:"title"`
	Project      string                     `json:"project"`
	Why          string                     `json:"why"`
	Capabilities []spec.Capability          `json:"capabilities"`
	Glossary     []spec.Term                `json:"glossary"`
	Design       string                     `json:"design"`
	Integrations []integrations.Integration `json:"integrations,omitempty"`
}

type answer struct {
	Message      string                   `json:"message"`
	MustHaves    map[string]spec.MustHave `json:"must_haves"`
	Refused      []string                 `json:"refused"`
	Questions    []askedQuestion          `json:"questions"`
	DefaultsUsed []string                 `json:"defaults_used"`
	Change       draftChange              `json:"change"`
	MockUI       *MockUISpec              `json:"mock_ui"`
}

func decodeAnswer(args map[string]any) (answer, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return answer{}, err
	}
	var a answer
	if err := json.Unmarshal(raw, &a); err != nil {
		return answer{}, err
	}
	return a, nil
}

var (
	spaceRe         = regexp.MustCompile(`\s+`)
	refusalRe       = regexp.MustCompile(`(?i)\b(you decide|you choose|you pick|up to you|your call|you tell me|whatever you (think|want|like|prefer)|i (really )?(don'?t|do not) care|doesn'?t matter|does not matter|surprise me|skip (it|this|that|them|everything)|(decide|pick|choose)( (it|them))? for me)\b`)
	techQuestionRe  = regexp.MustCompile(`(?i)\b(react|vite|webpack|tailwind|hono|cloudflare|d1|postgres(?:ql)?|mysql|sqlite|mongodb|graphql|typescript|javascript|vitest|playwright|stryker|docker|kubernetes|nextjs|next\.js|svelte|vue|angular)\b`)
	explicitMockRe  = regexp.MustCompile(`(?i)\b(mock(?:\s+ui)?|mockup|wireframe|re-?draw|redesign|dark\s+mode|light\s+mode|colou?r\s+palette|palette|visual\s+preview|ui\s+preview)\b`)
	visualEditRe    = regexp.MustCompile(`(?i)\b(change|update|make|switch|turn|use|adjust|tweak|move|swap|replace|try|more|less|bigger|smaller|darker|lighter|brighter|warmer|cooler|softer|bolder)\b(?:\W+\w+){0,5}\W+\b(colou?rs?|fonts?|typography|layout|minimal|modern|spacious|compact|playful|calm|clean|warm|cool|pastel|navy|blue|green|red|purple|orange|pink|yellow|teal|black|white|gr[ae]y|darker|lighter|brighter|warmer|cooler|softer|bolder|hero|sidebar|nav(?:bar)?|footer|logo|spacing|text|headings?|headlines?)\b`)
	visualAdjNounRe = regexp.MustCompile(`(?i)\b(darker|lighter|brighter|warmer|cooler|bigger|smaller|cleaner|simpler|minimal|modern|spacious|compact|pastel|navy|blue|green|purple)\b(?:\W+\w+){0,3}\W+\b(look|feel|design|layout|theme|hero|header|footer|sidebar|text|fonts?|headings?|headlines?|colou?rs?|ui|page|screen)\b`)
)

func mockRedrawReason(st *state, thisTurn string, turnImages, pinned int, redrawRequested, mockApproved bool) string {
	if pinned > 0 {
		return fmt.Sprintf("the person pinned %d change requests on the mock UI (see your prompt); send a new mock_ui that answers them", pinned)
	}
	if st == nil || st.MockUI == nil {
		return ""
	}
	if redrawRequested {
		return "the person requested a change from the mock preview panel; send an updated mock_ui that reflects their request"
	}
	if turnImages > 0 {
		return "the person attached a reference image while a mock UI already exists; send an updated mock_ui reflecting their visual direction (layout, colors, and copy)"
	}
	if explicitMockRe.MatchString(thisTurn) {
		return "the person asked to update the mock preview; send an updated mock_ui that reflects their request"
	}
	if !mockApproved && (visualEditRe.MatchString(thisTurn) || visualAdjNounRe.MatchString(thisTurn)) {
		return "the person asked for a visual or layout change while a mock UI already exists; send an updated mock_ui that reflects their request"
	}
	return ""
}

func questionTechTerm(aq askedQuestion) string {
	if m := techQuestionRe.FindString(aq.Text); m != "" {
		return m
	}
	for _, opt := range aq.Options {
		if m := techQuestionRe.FindString(opt.Label); m != "" {
			return m
		}
		if m := techQuestionRe.FindString(opt.Description); m != "" {
			return m
		}
	}
	return ""
}

func normalize(s string) string {
	return strings.ToLower(spaceRe.ReplaceAllString(strings.TrimSpace(s), " "))
}

func said(words, quote string) bool {
	q := normalize(quote)
	return q != "" && strings.Contains(normalize(words), q)
}

func saidWord(words, word string) bool {
	return word != "" && regexp.MustCompile(`(?i)\b`+regexp.QuoteMeta(word)+`\b`).MatchString(words)
}

func reusedID(pc *projectContext, change spec.Change) error {
	if slices.Contains(pc.Changes, change.ID) {
		return fmt.Errorf("change.id: %q is an earlier change of %s; give this request a new id", change.ID, pc.Name)
	}
	for _, l := range change.Requirements() {
		ids := []string{l.Requirement.ID}
		for _, s := range l.Requirement.Scenarios {
			ids = append(ids, s.ID)
		}
		for _, id := range ids {
			if slices.Contains(pc.IDs, id) {
				return fmt.Errorf("%s is already used by an earlier change of %s; give it a new id (continue the numbering)", id, pc.Name)
			}
		}
	}
	return nil
}

func handBackPhrase(text string) string { return refusalRe.FindString(text) }

type merged struct {
	Message   string
	Change    spec.Change
	MustHaves spec.MustHaves
	Refused   []string
	Questions []Question
	Used      []string
	Warnings  []spec.Problem
	MockUI    *MockUISpec
}

type turnCheckInput struct {
	State        *state
	Words        string
	Request      string
	Asked        []string
	HandBack     string
	RedrawReason string
}

func check(cat loadedCatalogue, in turnCheckInput, args map[string]any) (merged, error) {
	st, words, request, asked, handBack := in.State, in.Words, in.Request, in.Asked, in.HandBack
	if vs := schema.Validate(argsSchema(), args); len(vs) > 0 {
		return merged{}, fmt.Errorf("the call does not match the schema of %s:\n%s", ToolName, schema.Message(vs))
	}
	a, err := decodeAnswer(args)
	if err != nil {
		return merged{}, err
	}
	out := merged{Message: strings.TrimSpace(a.Message)}
	if a.MockUI != nil {
		if err := checkMockUI(a.MockUI); err != nil {
			return merged{}, err
		}
		out.MockUI = a.MockUI
	} else if in.RedrawReason != "" {
		return merged{}, fmt.Errorf("%s", in.RedrawReason)
	}

	mh := st.MustHaves
	for _, key := range spec.MustHaveKeys {
		given, ok := a.MustHaves[key]
		if !ok {
			continue
		}
		if prev := mh.Get(key); prev.Given() && prev.Text == given.Text && prev.Quote == given.Quote {
			continue
		}
		if !said(words, given.Quote) {
			return merged{}, fmt.Errorf("must_haves.%s: the quote %q is not in what the person said. Quote their own words exactly, or leave %s out if they have not given it", key, given.Quote, key)
		}
		mh.Set(key, spec.MustHave{Text: strings.TrimSpace(given.Text), Quote: strings.TrimSpace(given.Quote)})
	}

	refused := map[string]bool{}
	for _, k := range a.Refused {
		refused[k] = true
		if _, filled := a.MustHaves[k]; filled {
			return merged{}, fmt.Errorf("%s is in both refused and must_haves; the person cannot have both given and refused it", k)
		}
	}
	if handBack != "" {
		for _, k := range asked {
			if !mh.Get(k).Given() {
				refused[k] = true
			}
		}
	}
	for _, k := range spec.MustHaveKeys {
		if !refused[k] || mh.Get(k).Given() {
			continue
		}
		if cat.suggested(k) {
			mh.Set(k, spec.MustHave{Text: lastRecommended(cat, st, k), Quote: handBack})
			continue
		}
		out.Refused = append(out.Refused, k)
	}

	whyGiven := map[string]bool{}
	for _, aq := range a.Questions {
		if term := questionTechTerm(aq); term != "" && !saidWord(words, term) {
			return merged{}, fmt.Errorf("question %q asks about technical tool %q that the person did not mention; pick technical choices from the catalogue instead and ask only plain project questions", aq.Text, term)
		}
		k := aq.MustHave
		if k == OpenPoint {
			if handBack != "" {
				return merged{}, fmt.Errorf("the person asked you to decide this turn (they said %q): write your recommended answer to %q in the change with source accepted, and ask no open_point", handBack, aq.Text)
			}
			r := strings.TrimSpace(aq.Recommended)
			if r == "" {
				return merged{}, fmt.Errorf("the open point %q has no recommended answer; give one the person can accept by saying yes", aq.Text)
			}
			out.Questions = append(out.Questions, Question{MustHave: OpenPoint, Text: strings.TrimSpace(aq.Text), Recommended: r, Kind: aq.Kind, Options: aq.Options, AllowCustom: aq.AllowCustom})
			continue
		}
		if mh.Get(k).Given() {
			continue
		}
		q := cat.stockQuestion(k)
		q.Text = strings.TrimSpace(aq.Text)
		q.Kind = aq.Kind
		q.Options = aq.Options
		q.AllowCustom = aq.AllowCustom
		if r := strings.TrimSpace(aq.Recommended); r != "" {
			q.Recommended = r
		} else if handBack != "" {
			q.Recommended = lastRecommended(cat, st, k)
		}
		if whyGiven[k] {
			q.Why = ""
		}
		whyGiven[k] = true
		out.Questions = append(out.Questions, q)
	}
	if !slices.ContainsFunc(out.Questions, func(q Question) bool { return q.MustHave != OpenPoint }) {
		for _, k := range mh.Missing() {
			q := cat.stockQuestion(k)
			if handBack != "" && q.Recommended == "" {
				q.Recommended = lastRecommended(cat, st, k)
			}
			out.Questions = append(out.Questions, q)
		}
	}

	used := map[string]bool{}
	for _, id := range a.DefaultsUsed {
		if _, ok := cat.defaultFor(id); !ok {
			return merged{}, fmt.Errorf("defaults_used: %q is not an entry of the catalogue; use only the ids it lists", id)
		}
		used[id] = true
	}
	for _, id := range st.Used {
		used[id] = true
	}
	for i, cp := range a.Change.Capabilities {
		for j, r := range cp.Requirements {
			if r.Decision == "" {
				continue
			}
			entry := strings.TrimPrefix(r.Decision, "dy-")
			if _, ok := cat.defaultFor(entry); !ok {
				return merged{}, fmt.Errorf("change.capabilities[%d].requirements[%d].decision: %q is not an entry of the catalogue", i, j, r.Decision)
			}
			if !used[entry] {
				return merged{}, fmt.Errorf("requirement %s rests on the catalogue entry %q, which is missing from defaults_used", r.ID, entry)
			}
			a.Change.Capabilities[i].Requirements[j].Decision = decisionID(entry)
		}
	}

	change := spec.Change{
		ID: a.Change.ID, Title: a.Change.Title, Project: a.Change.Project, Request: request, Why: a.Change.Why,
		MustHaves: mh, Capabilities: a.Change.Capabilities, Glossary: a.Change.Glossary,
		Design: strings.TrimSpace(a.Change.Design), Integrations: a.Change.Integrations,
	}
	if st.ChangeID != "" && (st.Project == nil || !slices.Contains(st.Project.Changes, st.ChangeID)) {
		change.ID = st.ChangeID
	}
	if pc := st.Project; pc != nil {
		change.Project, change.BuildsOn, change.ExistingProject, change.Repository = pc.Name, pc.Changes, true, pc.Repository
		if err := reusedID(pc, change); err != nil {
			return merged{}, err
		}
	}
	for _, id := range sortedUsed(cat, used) {
		d, _ := cat.defaultFor(id)
		change.Decisions = append(change.Decisions, spec.Decision{
			ID: decisionID(id), Question: d.Question, Options: d.options(), Choice: d.Default, Reason: d.Reason,
			Source: spec.DecidedForYou, Changeable: true,
		})
	}
	for _, l := range change.Requirements() {
		if r := l.Requirement; r.Source == spec.Said && r.Turn > 0 && !personSpokeIn(st, r.Turn) {
			return merged{}, fmt.Errorf("%s: the person said nothing in turn %d; name the turn in which they said it (this is turn %d)", r.ID, r.Turn, st.Turns)
		}
	}
	if problems := spec.Lint(change); len(problems) > 0 {
		return merged{}, fmt.Errorf("the draft change breaks the spec contract; fix these and call again:\n%s", problemList(problems))
	}
	var plainWords []spec.Problem
	plainView := change
	plainView.Decisions = nil
	for _, p := range spec.LintPlain(spec.Plain(plainView)) {
		if p.Rule == spec.RulePlainWord && !saidWord(words, p.Word) {
			plainWords = append(plainWords, p)
		} else {
			out.Warnings = append(out.Warnings, p)
		}
	}
	if len(plainWords) > 0 {
		return merged{}, fmt.Errorf("the plain view the person reads uses words it must not; reword the requirements and scenarios:\n%s", problemList(plainWords))
	}
	if msg := spaceRe.ReplaceAllString(a.Message, " "); strings.TrimSpace(msg) == "" {
		return merged{}, fmt.Errorf("message is empty")
	}
	if ps := spec.LintPlain(a.Message); len(ps) > 0 {
		for _, p := range ps {
			if p.Rule == spec.RulePlainWord && !saidWord(words, p.Word) {
				return merged{}, fmt.Errorf("message: %s (%s). The person reads this message in plain words", p.Message, p.Where)
			}
		}
	}
	out.Change, out.MustHaves, out.Used = change, mh, sortedUsed(cat, used)
	return out, nil
}

func lastRecommended(cat loadedCatalogue, st *state, key string) string {
	var offered []string
	for _, q := range st.Questions {
		if r := strings.TrimSpace(q.Recommended); q.MustHave == key && r != "" {
			offered = append(offered, r)
		}
	}
	if len(offered) == 0 {
		return cat.stockQuestion(key).Recommended
	}
	return strings.Join(offered, "; ")
}

func openPoints(qs []Question) []Question {
	var out []Question
	for _, q := range qs {
		if q.MustHave == OpenPoint {
			out = append(out, q)
		}
	}
	return out
}

func personSpokeIn(st *state, turn int) bool {
	if turn == st.Turns {
		return true
	}
	for _, m := range st.Messages {
		if m.From == "person" && m.Turn == turn {
			return true
		}
	}
	return false
}

func sortedUsed(cat loadedCatalogue, used map[string]bool) []string {
	var out []string
	for _, d := range cat.Defaults {
		if used[d.ID] {
			out = append(out, d.ID)
		}
	}
	return out
}

func problemList(ps []spec.Problem) string {
	const most = 12
	var b strings.Builder
	for i, p := range ps {
		if i == most {
			fmt.Fprintf(&b, "- ... and %d more\n", len(ps)-most)
			break
		}
		fmt.Fprintf(&b, "- %s\n", p)
	}
	return strings.TrimRight(b.String(), "\n")
}
