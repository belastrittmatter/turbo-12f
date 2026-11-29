package metrics

import (
	"regexp"
	"strings"
	"time"
)

// Question metric names. docs/metrics.md defines each.
const (
	QuestionsAsked        = "questions.asked"
	QuestionsRounds       = "questions.rounds"
	QuestionsCustomRate   = "questions.custom_answer_rate"
	QuestionsDefaultRate  = "questions.default_rate"
	QuestionsReasked      = "questions.reasked_topics"
	QuestionsPlanChange   = "questions.plan_change_rate"
	QuestionsTimeToAccept = "questions.time_to_confirm"
)

var (
	answerBlock  = regexp.MustCompile(`(?m)^\d+\. ([^\n]+)\nAnswer: `)
	deferPhrases = regexp.MustCompile(`(?i)^(not sure|i'?m not sure|you decide|decide for me|up to you|whatever|no preference|pick (the )?best|best default)`)
	nonWord      = regexp.MustCompile(`[^a-z0-9]+`)
)

func norm(s string) string {
	return strings.Trim(nonWord.ReplaceAllString(strings.ToLower(s), " "), " ")
}

type askedQuestion struct {
	id, text, mustHave, recommended string
	options                         []option
	turn                            int
}

type option struct {
	label, value string
	recommended  bool
}

func questionOf(e Event) askedQuestion {
	q := askedQuestion{id: str(e.Detail["id"]), text: str(e.Detail["text"]), mustHave: str(e.Detail["must_have"]),
		recommended: str(e.Detail["recommended"]), turn: int(num(e.Detail["turn"]))}
	if list, ok := e.Detail["options"].([]any); ok {
		for _, item := range list {
			m, _ := item.(map[string]any)
			o := option{label: str(m["label"]), value: str(m["value"])}
			o.recommended, _ = m["recommended"].(bool)
			if o.label != "" || o.value != "" {
				q.options = append(q.options, o)
			}
		}
	}
	return q
}

func (q askedQuestion) optionNamed(answer string) (option, bool) {
	a := norm(answer)
	for _, o := range q.options {
		if a != "" && (a == norm(o.label) || a == norm(o.value)) {
			return o, true
		}
	}
	return option{}, false
}

// suggested is true when the answer is the factory's own suggestion: the recommended text or option.
func (q askedQuestion) suggested(answer string) bool {
	a := norm(answer)
	if a == "" {
		return false
	}
	if q.recommended != "" && a == norm(q.recommended) {
		return true
	}
	if o, ok := q.optionNamed(answer); ok && (o.recommended || (q.recommended != "" && (norm(o.label) == norm(q.recommended) || norm(o.value) == norm(q.recommended)))) {
		return true
	}
	return false
}

func sameQuestionText(asked, answered string) bool {
	a, b := norm(asked), norm(answered)
	return a != "" && b != "" && (a == b || strings.HasPrefix(a, b) || strings.HasPrefix(b, a))
}

// answersTo reads a person's message against the batch it answers: numbered "Answer:" blocks answer the
// questions they name; a plain reply to a batch of exactly one question answers that question.
func answersTo(text string, batch []askedQuestion) map[int]string {
	out := map[int]string{}
	text = strings.TrimSpace(text)
	spans := answerBlock.FindAllStringSubmatchIndex(text, -1)
	if len(spans) == 0 || spans[0][0] != 0 {
		if len(batch) == 1 && text != "" {
			out[0] = text
		}
		return out
	}
	for i, sp := range spans {
		end := len(text)
		if i+1 < len(spans) {
			end = spans[i+1][0]
		}
		asked, answer := text[sp[2]:sp[3]], strings.TrimSpace(text[sp[1]:end])
		for j, q := range batch {
			if _, taken := out[j]; !taken && sameQuestionText(q.text, asked) {
				out[j] = answer
				break
			}
		}
	}
	return out
}

func decidedFor(v any) int {
	switch x := v.(type) {
	case []any:
		return len(x)
	case float64:
		return int(x)
	case int:
		return x
	}
	return 0
}

// QuestionSamples measures the questions the factory asked in a conversation, from its events.
func QuestionSamples(conversation, project string, events []Event) []Sample {
	var (
		batches        [][]askedQuestion // context questions, one batch per turn
		asked          int
		touched        bool
		first, confirm time.Time
		last           time.Time
		plans, changes int
		answered       int
		custom, custOf int
		defaulted      int
		decided        int
		topicTurns     = map[string]map[int]bool{}
	)
	for _, e := range events {
		switch e.Type {
		case EvQuestion, EvInput, EvAnswer, EvSpecWritten, EvConfirmed:
			touched = true
			last = e.Time()
		}
		switch e.Type {
		case EvQuestion:
			asked++
			if e.Lane != "" {
				continue
			}
			q := questionOf(e)
			if n := len(batches); n == 0 || len(batches[n-1]) == 0 || batches[n-1][0].turn != q.turn {
				batches = append(batches, nil)
			}
			batches[len(batches)-1] = append(batches[len(batches)-1], q)
			key := q.mustHave
			if key == "" {
				key = norm(q.text)
			}
			if topicTurns[key] == nil {
				topicTurns[key] = map[int]bool{}
			}
			topicTurns[key][q.turn] = true
		case EvInput:
			if e.Lane != "" {
				continue
			}
			if first.IsZero() {
				first = e.Time()
			}
			text := str(e.Detail["text"])
			if plans > 0 && strings.HasPrefix(strings.ToLower(text), "change the plan:") {
				changes++
			}
			if len(batches) == 0 {
				continue
			}
			batch := batches[len(batches)-1]
			for idx, ans := range answersTo(text, batch) {
				q := batch[idx]
				answered++
				if len(q.options) > 0 {
					custOf++
					if !allPartsAreOptions(q, ans) {
						custom++
					}
				}
				if q.suggested(ans) || deferPhrases.MatchString(strings.TrimSpace(ans)) || strings.HasPrefix(str(e.Detail["by"]), "factory:") {
					defaulted++
				}
			}
			batches = append(batches, nil) // the batch is answered; the next question starts a new one
		case EvSpecWritten:
			if gate, ok := e.Detail["gate_open"].(bool); ok && !gate {
				plans++
			}
			decided += decidedFor(e.Detail["decided_for_you"])
		case EvConfirmed:
			if confirm.IsZero() {
				confirm = e.Time()
			}
		}
	}
	if !touched {
		return nil
	}
	reasked := 0
	for _, turns := range topicTurns {
		if len(turns) >= 2 {
			reasked++
		}
	}
	rounds := 0
	for _, w := range WaitsFromEvents(conversation, project, events) {
		if w.Kind == WaitQuestion {
			rounds++
		}
	}
	base := Sample{Scope: ScopeQuestions, Project: project, Conversation: conversation, At: last, Source: "events"}
	mk := func(metric, unit string, v float64, dims map[string]any) Sample {
		s := base
		s.Key, s.Metric, s.Unit, s.Value, s.Dims = "q:"+conversation+":"+metric, metric, unit, v, dims
		return s
	}
	out := []Sample{
		mk(QuestionsAsked, "count", float64(asked), nil),
		mk(QuestionsRounds, "count", float64(rounds), nil),
		mk(QuestionsReasked, "count", float64(reasked), nil),
	}
	if custOf > 0 {
		out = append(out, mk(QuestionsCustomRate, "ratio", float64(custom)/float64(custOf), map[string]any{"custom": custom, "withOptions": custOf}))
	}
	if den := answered + decided; den > 0 {
		out = append(out, mk(QuestionsDefaultRate, "ratio", float64(defaulted+decided)/float64(den),
			map[string]any{"defaulted": defaulted, "decidedForYou": decided, "answered": answered}))
	}
	if plans > 0 {
		out = append(out, mk(QuestionsPlanChange, "ratio", float64(changes)/float64(plans), map[string]any{"plans": plans, "changes": changes}))
	}
	if !first.IsZero() && !confirm.IsZero() && !confirm.Before(first) {
		waited := 0.0
		for _, w := range WaitsFromEvents(conversation, project, events) {
			if !w.Answered.IsZero() {
				waited += w.Answered.Sub(w.Asked).Seconds()
			}
		}
		s := mk(QuestionsTimeToAccept, "seconds", confirm.Sub(first).Seconds(), map[string]any{"waitSeconds": waited})
		s.At = confirm
		out = append(out, s)
	}
	return out
}

func allPartsAreOptions(q askedQuestion, answer string) bool {
	if _, ok := q.optionNamed(answer); ok {
		return true
	}
	parts := strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ';' || r == '\n' })
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if _, ok := q.optionNamed(p); !ok {
			return false
		}
	}
	return true
}
