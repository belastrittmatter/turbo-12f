package contextcreator

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

var Moves = []string{"capture", "mirror", "ask", "confirm"}

type BulletUpdate struct {
	ID    string
	Text  *string
	Tag   *string
	Quote *string
	Turn  *int
}

type GapChange struct {
	ID         string
	Text       *string
	Tier       *string
	Status     *string
	Default    *string
	Resolution *string
}

type TurnReply struct {
	Move            string
	Message         string
	Stage           string
	ConfirmAccepted bool
	Recommended     string
	Options         []string
	Handover        bool
	Add             []Bullet
	Update          []BulletUpdate
	Remove          []string
	Gaps            []GapChange
	Map             []Bullet
	MapSeq          int
	GapList         []Gap
	GapSeq          int
}

type TurnContext struct {
	TurnsLeft    int
	FirstRun     bool
	Turns        int
	Bullets      []Bullet
	BulletSeq    int
	Gaps         []Gap
	GapSeq       int
	Said         map[int][]string
	AnsweredMove string
	Declined     bool
}

type CallError struct {
	Errors      []GateError
	GateRefused bool
	text        string
}

func (e *CallError) Error() string { return e.text }

func callErrors(errs ...GateError) *CallError {
	var lines []string
	for _, e := range errs {
		if e.Path == "" {
			lines = append(lines, "- "+e.Message)
		} else {
			lines = append(lines, "- "+e.Path+": "+e.Message)
		}
	}
	text := strings.Join(lines, "\n")
	if len(errs) == 1 {
		text = strings.TrimPrefix(text, "- ")
	}
	return &CallError{Errors: errs, text: text}
}

func callError(rule, path, format string, a ...any) *CallError {
	return callErrors(GateError{Gate: "call", Rule: rule, Path: path, Message: fmt.Sprintf(format, a...)})
}

type rawTurn struct {
	Move     string `json:"move"`
	Message  string `json:"message"`
	Stage    string `json:"stage"`
	MapDelta struct {
		Add []struct {
			Section string `json:"section"`
			Text    string `json:"text"`
			Tag     string `json:"tag"`
			Quote   string `json:"quote"`
			Turn    *int   `json:"turn"`
		} `json:"add"`
		Update []struct {
			ID    string  `json:"id"`
			Text  *string `json:"text"`
			Tag   *string `json:"tag"`
			Quote *string `json:"quote"`
			Turn  *int    `json:"turn"`
		} `json:"update"`
		Remove []string `json:"remove"`
	} `json:"map_delta"`
	Gaps []struct {
		ID         string  `json:"id"`
		Text       *string `json:"text"`
		Tier       *string `json:"tier"`
		Status     *string `json:"status"`
		Default    *string `json:"default"`
		Resolution *string `json:"resolution"`
	} `json:"gaps"`
	ConfirmAccepted bool     `json:"confirm_accepted"`
	Recommended     string   `json:"recommended"`
	Options         []string `json:"options"`
}

func CheckTurn(args map[string]any, c TurnContext) (TurnReply, error) {
	var r TurnReply
	if err := ContactPersonTool.Check(args); err != nil {
		return r, schemaError(ContactPersonTool, args, err)
	}
	data, err := json.Marshal(args)
	if err != nil {
		return r, err
	}
	var raw rawTurn
	if err := json.Unmarshal(data, &raw); err != nil {
		return r, callError("schema", "", "wrong field type: %v", err)
	}
	r.Move, r.Message, r.Stage = raw.Move, raw.Message, raw.Stage
	r.ConfirmAccepted = raw.ConfirmAccepted
	r.Recommended, r.Options = strings.TrimSpace(raw.Recommended), raw.Options
	var errs []GateError
	add := func(rule, path, format string, a ...any) {
		errs = append(errs, GateError{Gate: "call", Rule: rule, Path: path, Message: fmt.Sprintf(format, a...)})
	}
	if strings.TrimSpace(r.Message) == "" {
		add("message", "message", "message is empty: it is what the person reads, so say something")
	}

	said := make(map[int][]string, len(c.Said))
	for turn, words := range c.Said {
		for _, s := range words {
			said[turn] = append(said[turn], normalize(s))
		}
	}
	bullets, seq := slices.Clone(c.Bullets), c.BulletSeq
	byID := func(id string) int { return slices.IndexFunc(bullets, func(b Bullet) bool { return b.ID == id }) }
	checkSaid := func(path, quote string, turn *int) {
		switch {
		case strings.TrimSpace(quote) == "" || turn == nil:
			add("said-quote", path, "a bullet tagged said needs quote (the person's own words) and turn (the turn they said it in)")
		case *turn > c.Turns:
			add("said-quote", path, "turn %d has not happened: the person has spoken in turns 0 to %d", *turn, c.Turns)
		case !slices.ContainsFunc(said[*turn], func(s string) bool { return containsWords(s, normalize(quote)) }):
			add("said-quote", path, "the quote %q is not in what the person said in turn %d (turn 0 is the brief and the attachments): quote their words "+
				"from that turn, give the turn they said it in, or tag the bullet accepted, assumed or open", quote, *turn)
		}
	}
	for i, a := range raw.MapDelta.Add {
		path := "map_delta.add[" + strconv.Itoa(i) + "]"
		if a.Tag == TagSaid {
			checkSaid(path+".quote", a.Quote, a.Turn)
		}
		seq++
		b := Bullet{ID: "b" + strconv.Itoa(seq), Section: a.Section, Text: a.Text, Tag: a.Tag, Quote: a.Quote}
		if a.Turn != nil {
			b.Turn = *a.Turn
		}
		if a.Tag != TagSaid {
			b.Quote, b.Turn = "", 0
		}
		bullets = append(bullets, b)
		r.Add = append(r.Add, b)
	}
	for i, u := range raw.MapDelta.Update {
		path := "map_delta.update[" + strconv.Itoa(i) + "]"
		at := byID(u.ID)
		if at < 0 {
			add("map-id", path+".id", "there is no bullet %q in the map (ids are shown in the map: b1, b2 ...)", u.ID)
			continue
		}
		b := bullets[at]
		wasSaid := b.Tag == TagSaid
		if u.Text != nil {
			if strings.TrimSpace(*u.Text) == "" {
				add("text", path+".text", "text is blank: leave it out to keep the bullet's text")
			}
			b.Text = *u.Text
		}
		if u.Tag != nil {
			b.Tag = *u.Tag
		}
		if u.Quote != nil {
			b.Quote = *u.Quote
		}
		if u.Turn != nil {
			b.Turn = *u.Turn
		}
		if b.Tag == TagSaid {
			var turn *int
			if u.Turn != nil || wasSaid {
				turn = &b.Turn
			}
			checkSaid(path+".quote", b.Quote, turn)
		} else {
			b.Quote, b.Turn = "", 0
		}
		bullets[at] = b
		r.Update = append(r.Update, BulletUpdate{ID: u.ID, Text: u.Text, Tag: u.Tag, Quote: u.Quote, Turn: u.Turn})
	}
	for i, id := range raw.MapDelta.Remove {
		at := byID(id)
		if at < 0 {
			add("map-id", "map_delta.remove["+strconv.Itoa(i)+"]", "there is no bullet %q in the map", id)
			continue
		}
		bullets = slices.Delete(bullets, at, at+1)
		r.Remove = append(r.Remove, id)
	}

	gaps, gseq := slices.Clone(c.Gaps), c.GapSeq
	for i, g := range raw.Gaps {
		path := "gaps[" + strconv.Itoa(i) + "]"
		ch := GapChange{ID: g.ID, Text: g.Text, Tier: g.Tier, Status: g.Status, Default: g.Default, Resolution: g.Resolution}
		if g.Text != nil && strings.TrimSpace(*g.Text) == "" {
			add("gap", path+".text", "text is blank")
			continue
		}
		var gap Gap
		if g.ID == "" {
			if g.Text == nil || g.Tier == nil {
				add("gap", path, "a new gap (no id) needs text and tier")
				continue
			}
			gseq++
			gap = Gap{ID: "g" + strconv.Itoa(gseq), Status: GapOpen}
		} else {
			at := slices.IndexFunc(gaps, func(x Gap) bool { return x.ID == g.ID })
			if at < 0 {
				add("gap", path+".id", "there is no gap %q (leave id out for a new gap)", g.ID)
				continue
			}
			gap = gaps[at]
		}
		if g.Text != nil {
			gap.Text = *g.Text
		}
		if g.Tier != nil {
			gap.Tier = *g.Tier
		}
		if g.Status != nil {
			gap.Status = *g.Status
		}
		if g.Default != nil {
			gap.Default = *g.Default
		}
		if g.Resolution != nil {
			gap.Resolution = *g.Resolution
		}
		if gap.Tier == TierDefaultOffered && strings.TrimSpace(gap.Default) == "" {
			add("gap", path+".default", "a default-offered gap carries the default that is used when the person skips it")
			continue
		}
		if g.ID == "" {
			gaps = append(gaps, gap)
		} else {
			gaps[slices.IndexFunc(gaps, func(x Gap) bool { return x.ID == g.ID })] = gap
		}
		r.Gaps = append(r.Gaps, ch)
	}

	if r.Move == "confirm" && c.TurnsLeft > 0 {
		if open := openMustSettle(gaps); len(open) > 0 {
			var list []string
			for _, g := range open {
				list = append(list, fmt.Sprintf("%s (%s)", g.ID, g.Text))
			}
			add("confirm-open-gap", "move", "no confirm while a must-settle gap is open: %s. Settle it with the person first (status settled, with how)",
				strings.Join(list, "; "))
		}
	}
	if r.ConfirmAccepted {
		switch {
		case c.Declined:
			add("confirm-accepted", "confirm_accepted", "the person picked the option that says no to your confirm: they did not accept it; ask what they want to change")
		case c.AnsweredMove != "confirm":
			last := "none"
			if c.AnsweredMove != "" {
				last = c.AnsweredMove
			}
			add("confirm-accepted", "confirm_accepted", "confirm_accepted is true only when the person's latest message answers your confirm; "+
				"the move they answered is %s", last)
		case r.Move != "confirm":
			add("confirm-accepted", "move", "a call with confirm_accepted true has the move confirm")
		}
	}
	if r.Move == "confirm" && len(r.Options) > 0 {
		add("confirm-options", "options", "the options of a confirm are fixed by the factory (yes, hand it over; no, change something): leave options out")
	}
	for i, o := range r.Options {
		if strings.TrimSpace(o) == "" {
			add("options", "options["+strconv.Itoa(i)+"]", "an option must not be blank")
		}
	}
	r.Handover = r.ConfirmAccepted || c.TurnsLeft <= 0
	if len(errs) > 0 {
		return r, callErrors(errs...)
	}
	r.Map, r.MapSeq, r.GapList, r.GapSeq = bullets, seq, gaps, gseq
	return r, nil
}

func schemaError(tool Tool, args map[string]any, err error) *CallError {
	var errs []GateError
	for _, v := range schemaViolations(tool, args) {
		errs = append(errs, GateError{Gate: "call", Rule: "schema", Path: v.Path, Message: v.Message})
	}
	c := callErrors(errs...)
	c.text = err.Error()
	return c
}

func turnsLeft(st *State) int {
	return max(0, st.MaxTurns-(st.Turns+1))
}

type sessionFail struct {
	status      string
	detail      string
	errs        []GateError
	gateRefused bool
	what        string
}

func (f *sessionFail) Error() string {
	return fmt.Sprintf("%s ended %q: %s", f.what, f.status, f.detail)
}

func (e *Engine) turnContext(st *State, turns []Turn, attachments []namedText) TurnContext {
	said := map[int][]string{0: {st.Request}}
	for _, a := range attachments {
		said[0] = append(said[0], a.text)
	}
	for _, t := range turns {
		if t.Speaker == SpeakerPerson && t.N > 0 {
			said[t.N] = append(said[t.N], t.Message)
		}
	}
	return TurnContext{TurnsLeft: turnsLeft(st), FirstRun: st.FirstRun, Turns: st.Turns, Bullets: st.Map, BulletSeq: st.MapSeq,
		Gaps: st.Gaps, GapSeq: st.GapSeq, Said: said, AnsweredMove: answeredMove(turns), Declined: declinedConfirm(turns)}
}

func answeredMove(turns []Turn) string {
	i := len(turns)
	for i > 0 && turns[i-1].Speaker == SpeakerPerson {
		i--
	}
	if i == 0 || i == len(turns) || turns[i-1].Withheld || turns[i-1].Done {
		return ""
	}
	return turns[i-1].Move
}

func declinedConfirm(turns []Turn) bool {
	return answeredMove(turns) == "confirm" && turns[len(turns)-1].Message == ConfirmChange
}

func containsWords(text, quote string) bool {
	first, _ := utf8.DecodeRuneInString(quote)
	last, _ := utf8.DecodeLastRuneInString(quote)
	for from := 0; from <= len(text); {
		i := strings.Index(text[from:], quote)
		if i < 0 {
			return false
		}
		i += from
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(quote):])
		if (i == 0 || !isWordRune(first) || !isWordRune(before)) && (i+len(quote) == len(text) || !isWordRune(last) || !isWordRune(after)) {
			return true
		}
		from = i + 1
	}
	return false
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func (e *Engine) runTurn(st *State) (*TurnReply, *sessionFail, error) {
	fr, _, err := e.frameOf(st)
	if err != nil {
		return nil, nil, err
	}
	turns, err := e.store.Transcript(st.ID)
	if err != nil {
		return nil, nil, err
	}
	attachments, err := e.attachments(st)
	if err != nil {
		return nil, nil, err
	}
	files, err := e.readables(st, fr, turns)
	if err != nil {
		return nil, nil, err
	}
	tc := e.turnContext(st, turns, attachments)
	prompt, err := render(creatorTurnFile, turnInput{
		FirstRun: st.FirstRun, Brief: strings.TrimRight(st.Request, "\n"), Index: indexText(files, !fr.Has),
		Transcript: renderTranscript(turns, max(1, st.Turns-e.recentTurns()+1)), TurnsLeft: tc.TurnsLeft, Map: MapText(st.Map), Gaps: GapsText(st.Gaps),
		Problems: problemsText(st.Problems), BuilderGaps: gapsText(st.BuilderGaps), Errors: errorsText(st.Errors),
	})
	if err != nil {
		return nil, nil, err
	}
	sess, err := e.sessionFiles(st, KindTurn)
	if err != nil {
		return nil, nil, err
	}
	var accepted *TurnReply
	var last *CallError
	onCall := func(name string, args map[string]any) (bool, string, bool) {
		switch name {
		case "read_file":
			text, err := readFile(files, args)
			if err != nil {
				return false, err.Error(), false
			}
			return true, text, false
		case "contact_person":
		default:
			return false, fmt.Sprintf("unknown tool %q: the tools are contact_person and read_file", name), false
		}
		reply, err := CheckTurn(args, tc)
		if err != nil {
			ce, _ := err.(*CallError)
			if ce == nil {
				ce = callError("call", "", "%v", err)
			}
			last = ce
			return false, err.Error(), false
		}
		accepted = &reply
		return true, "accepted", true
	}
	began := e.Now()
	outcome, err := e.run(st, sess, CreatorSystemFile, prompt, []map[string]any{ContactPersonTool.Def(), ReadFileTool.Def()}, onCall, creatorModelTurns)
	if err != nil {
		return nil, nil, err
	}
	st.addUsage(usageOf(KindTurn, st.Config.promptOf(CreatorSystemFile), st.Turns+1, outcome, began))
	if outcome.Status != omprpc.StatusAccepted || accepted == nil {
		fail := &sessionFail{status: outcome.Status, detail: outcome.Detail, what: fmt.Sprintf("the Context creator's turn %d", st.Turns+1)}
		if last != nil {
			fail.errs = last.Errors
			fail.gateRefused = outcome.Status == omprpc.StatusRejected && last.GateRefused
		}
		return nil, fail, nil
	}
	return accepted, nil, nil
}

func (e *Engine) applyTurn(st *State, r *TurnReply, now time.Time) (*Contact, error) {
	st.Turns++
	st.Map, st.MapSeq, st.Gaps, st.GapSeq = r.Map, r.MapSeq, r.GapList, r.GapSeq
	st.Stage = r.Stage
	st.Errors = nil
	t := Turn{N: st.Turns, Speaker: SpeakerCreator, Move: r.Move, Message: r.Message, Done: r.Handover, At: now.UTC().Format(time.RFC3339)}
	if !r.Handover {
		t.Message = problemPrefix(st) + r.Message
		st.Next, st.PausedFor = NextTurn, PausedPerson
		contact := &Contact{Move: r.Move, Turn: st.Turns, Message: t.Message, Recommended: r.Recommended, Options: r.Options}
		if r.Move == "confirm" {
			contact.Options = ConfirmOptions()
		}
		t.Recommended, t.Options = contact.Recommended, contact.Options
		st.Pending = contact
		return contact, e.store.Append(st.ID, t)
	}
	st.Handover = &t
	st.Accepted, st.AcceptedBy, st.Forced = r.ConfirmAccepted, "", !r.ConfirmAccepted
	if r.ConfirmAccepted {
		st.AcceptedBy = st.LastAuthor
	}
	st.Next, st.PausedFor, st.Pending = NextSpec, "", nil
	return nil, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
