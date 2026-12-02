package decisions

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/orchestrator"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const (
	LabelNeedDecision       = "need-decision"
	BotMarker               = "<!-- t12-bot -->"
	EvDecisionIssueOpened   = "decision-issue-opened"
	EvDecisionIssueResolved = "decision-issue-resolved"
)

type Metadata struct {
	RequestID   string
	Lane        string
	Step        string
	QuestionSeq int
}

type PendingQuestion struct {
	RequestID   string
	Lane        string
	Step        string
	Role        string
	TaskTitle   string
	Question    string
	Options     []string
	Recommended string
	QuestionSeq int
}

type OpenIssue struct {
	RequestID   string
	Lane        string
	Step        string
	Repo        string
	Ref         string
	URL         string
	Number      int
	QuestionSeq int
}

var (
	metaRe   = regexp.MustCompile(`<!--\s*t12-decision:\s*([^>]*?)\s*-->`)
	choiceRe = regexp.MustCompile(`(?is)^\s*(?:option\s+)?([A-Z])\b(?:\s*[:.\-—)]\s*|\s+|$)(.*)$`)
	optRowRe = regexp.MustCompile(`(?m)^-\s+\*\*Option\s+([A-Z]):\*\*\s*(.+?)\s*$`)
)

func optionLetter(idx int) string {
	if idx < 0 || idx >= 26 {
		return strconv.Itoa(idx + 1)
	}
	return string(rune('A' + idx))
}

func FormatIssue(meta Metadata, taskTitle, asker, question string, options []string, recommended string) (title, body string) {
	concise := strings.TrimSpace(taskTitle)
	if concise == "" {
		concise = strings.TrimSpace(question)
	}
	concise = strings.Join(strings.Fields(concise), " ")
	if r := []rune(concise); len(r) > 72 {
		concise = string(r[:69]) + "..."
	}
	title = "[Need Decision] " + cmp.Or(concise, meta.Lane, meta.RequestID)

	var b strings.Builder
	b.WriteString("A factory lane paused and needs a human decision before continuing.\n\n")
	if strings.TrimSpace(taskTitle) != "" {
		fmt.Fprintf(&b, "- **Task:** %s\n", strings.TrimSpace(taskTitle))
	}
	fmt.Fprintf(&b, "- **Request:** `%s`\n", meta.RequestID)
	if meta.Lane != "" {
		fmt.Fprintf(&b, "- **Lane:** `%s`\n", meta.Lane)
	}
	if meta.Step != "" {
		fmt.Fprintf(&b, "- **Step:** `%s`\n", meta.Step)
	}
	if strings.TrimSpace(asker) != "" {
		fmt.Fprintf(&b, "- **Asked by:** `%s`\n", strings.TrimSpace(asker))
	}

	b.WriteString("\n### Question\n\n")
	b.WriteString(strings.TrimSpace(question))
	b.WriteString("\n")

	if len(options) > 0 {
		b.WriteString("\n### Options\n\n")
		for i, opt := range options {
			fmt.Fprintf(&b, "- **Option %s:** %s\n", optionLetter(i), strings.TrimSpace(opt))
		}
	}
	if strings.TrimSpace(recommended) != "" {
		fmt.Fprintf(&b, "\n**Recommended:** %s\n", strings.TrimSpace(recommended))
	}

	b.WriteString("\n### How to reply\n\n")
	if len(options) > 0 {
		b.WriteString("Reply to this issue with `Option A`, `Option B`, `Option C`, or your custom decision. ")
	} else {
		b.WriteString("Reply to this issue with your decision. ")
	}
	b.WriteString("The factory will automatically record your reply and resume the paused lane.\n\n")
	fmt.Fprintf(&b, "<!-- t12-decision: request=%s lane=%s step=%s seq=%d -->\n",
		meta.RequestID, meta.Lane, meta.Step, meta.QuestionSeq)

	return title, b.String()
}

func ParseMetadata(body string) (Metadata, bool) {
	m := metaRe.FindStringSubmatch(body)
	if len(m) < 2 {
		return Metadata{}, false
	}
	var out Metadata
	for _, field := range strings.Fields(m[1]) {
		k, v, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		switch k {
		case "request":
			out.RequestID = v
		case "lane":
			out.Lane = v
		case "step":
			out.Step = v
		case "seq":
			out.QuestionSeq, _ = strconv.Atoi(v)
		}
	}
	if out.RequestID == "" || out.Lane == "" {
		return Metadata{}, false
	}
	return out, true
}

// SameQuestion reports whether two need-decision issue bodies ask the same thing: they are equal but for the
// metadata comment, which changes with every round.
func SameQuestion(a, b string) bool {
	return strings.TrimSpace(metaRe.ReplaceAllString(a, "")) == strings.TrimSpace(metaRe.ReplaceAllString(b, ""))
}

func extractOptions(issueBody string) map[string]string {
	opts := map[string]string{}
	for _, m := range optRowRe.FindAllStringSubmatch(issueBody, -1) {
		if len(m) == 3 {
			opts[strings.ToUpper(m[1])] = strings.TrimSpace(m[2])
		}
	}
	return opts
}

func ResolveReply(issueBody, commentBody string) string {
	trimmed := strings.TrimSpace(commentBody)
	if trimmed == "" {
		return ""
	}
	opts := extractOptions(issueBody)
	if len(opts) > 0 {
		if m := choiceRe.FindStringSubmatch(trimmed); len(m) == 3 {
			letter := strings.ToUpper(m[1])
			if optText, ok := opts[letter]; ok {
				res := fmt.Sprintf("Option %s: %s", letter, optText)
				if extra := strings.TrimSpace(m[2]); extra != "" {
					res += "\nAdditional context: " + extra
				}
				return res
			}
		}
	}
	return trimmed
}

func IsHumanReply(author, authorType, body string) bool {
	if strings.TrimSpace(body) == "" {
		return false
	}
	if strings.Contains(body, BotMarker) {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(authorType), "Bot") {
		return false
	}
	if strings.HasSuffix(strings.ToLower(strings.TrimSpace(author)), "[bot]") {
		return false
	}
	return true
}

func ParseAssignees(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	}) {
		user := strings.TrimPrefix(strings.TrimSpace(part), "@")
		if user == "" || seen[user] {
			continue
		}
		seen[user] = true
		out = append(out, user)
	}
	return out
}

func questionKey(lane string, seq int) string {
	return fmt.Sprintf("%s#%d", lane, seq)
}

func toStrings(v any) []string {
	switch xs := v.(type) {
	case []string:
		return xs
	case []any:
		var out []string
		for _, item := range xs {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	default:
		return nil
	}
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}

func PendingQuestions(reqID string, events []record.Event) []PendingQuestion {
	titles := map[string]string{}
	pending := map[string]PendingQuestion{}
	opened := map[string]bool{}

	for _, ev := range events {
		switch ev.Type {
		case orchestrator.EvTaskAdded:
			if id, _ := ev.Detail["id"].(string); id != "" {
				if t, _ := ev.Detail["title"].(string); t != "" {
					titles[id] = t
				}
			} else if ev.Lane != "" {
				if t, _ := ev.Detail["title"].(string); t != "" {
					titles[ev.Lane] = t
				}
			}
		case record.EvQuestion:
			q, _ := ev.Detail["question"].(string)
			if strings.TrimSpace(q) == "" || ev.Lane == "" {
				continue
			}
			rec, _ := ev.Detail["recommended"].(string)
			pending[ev.Lane] = PendingQuestion{
				RequestID:   reqID,
				Lane:        ev.Lane,
				Step:        ev.Step,
				Role:        ev.Role,
				TaskTitle:   titles[ev.Lane],
				Question:    strings.TrimSpace(q),
				Options:     toStrings(ev.Detail["options"]),
				Recommended: strings.TrimSpace(rec),
				QuestionSeq: ev.Seq,
			}
		case record.EvAnswer, record.EvLaneDone:
			delete(pending, ev.Lane)
		case EvDecisionIssueOpened:
			seq := toInt(ev.Detail["question_seq"])
			if ev.Lane != "" && seq > 0 {
				opened[questionKey(ev.Lane, seq)] = true
			}
		}
	}

	var out []PendingQuestion
	for _, ev := range events {
		if ev.Type != record.EvQuestion {
			continue
		}
		q, ok := pending[ev.Lane]
		if !ok || q.QuestionSeq != ev.Seq {
			continue
		}
		if opened[questionKey(q.Lane, q.QuestionSeq)] {
			continue
		}
		out = append(out, q)
	}
	return out
}

func OpenDecisionIssues(reqID string, events []record.Event) []OpenIssue {
	var issues []OpenIssue
	resolvedByRef := map[string]bool{}
	resolvedBySeq := map[string]bool{}
	laneAnsweredSeq := map[string]int{}

	for _, ev := range events {
		switch ev.Type {
		case EvDecisionIssueOpened:
			num := toInt(ev.Detail["number"])
			seq := toInt(ev.Detail["question_seq"])
			repo, _ := ev.Detail["repo"].(string)
			ref, _ := ev.Detail["ref"].(string)
			u, _ := ev.Detail["url"].(string)
			issues = append(issues, OpenIssue{
				RequestID:   reqID,
				Lane:        ev.Lane,
				Step:        ev.Step,
				Repo:        repo,
				Ref:         ref,
				URL:         u,
				Number:      num,
				QuestionSeq: seq,
			})
		case EvDecisionIssueResolved:
			if ref, _ := ev.Detail["ref"].(string); ref != "" {
				resolvedByRef[ref] = true
			}
			if num := toInt(ev.Detail["number"]); num > 0 {
				resolvedByRef[fmt.Sprintf("#%d", num)] = true
			}
			if seq := toInt(ev.Detail["question_seq"]); ev.Lane != "" && seq > 0 {
				resolvedBySeq[questionKey(ev.Lane, seq)] = true
			}
		case record.EvAnswer, record.EvLaneDone:
			if ev.Lane != "" && ev.Seq > laneAnsweredSeq[ev.Lane] {
				laneAnsweredSeq[ev.Lane] = ev.Seq
			}
		}
	}

	var open []OpenIssue
	for _, iss := range issues {
		if iss.Ref != "" && resolvedByRef[iss.Ref] {
			continue
		}
		if iss.Number > 0 && resolvedByRef[fmt.Sprintf("#%d", iss.Number)] {
			continue
		}
		if iss.Lane != "" && iss.QuestionSeq > 0 && resolvedBySeq[questionKey(iss.Lane, iss.QuestionSeq)] {
			continue
		}
		if iss.Lane != "" && iss.QuestionSeq > 0 && laneAnsweredSeq[iss.Lane] > iss.QuestionSeq {
			continue
		}
		if i := slices.IndexFunc(open, func(o OpenIssue) bool { return sameIssue(o, iss) }); i >= 0 {
			// One issue asked again for a later question (it was reused): keep the latest question.
			if iss.QuestionSeq > open[i].QuestionSeq {
				open[i] = iss
			}
			continue
		}
		open = append(open, iss)
	}
	return open
}

func sameIssue(a, b OpenIssue) bool {
	if a.Ref != "" && a.Ref == b.Ref {
		return true
	}
	return a.Number > 0 && a.Number == b.Number && a.Repo == b.Repo
}
