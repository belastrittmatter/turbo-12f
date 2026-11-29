package rolecontext

import (
	"fmt"
	"regexp"
	"strings"
)

// GivenAnswer is what the person answered to one question of a batch.
type GivenAnswer struct {
	ID       string `json:"id,omitempty"`
	MustHave string `json:"must_have,omitempty"`
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

func questionID(turn, index int) string { return fmt.Sprintf("q%d-%d", turn, index+1) }

const wallHeading = "To start, I still need:"

var (
	batchBlockRe  = regexp.MustCompile(`(?m)^\d+\. ([^\n]+)\nAnswer: `)
	wallLineRe    = regexp.MustCompile(`^\d+\. (.+)$`)
	suggestionSep = " My suggestion: "
)

// historyOf turns the stored messages into the history the person reads: each factory message carries the batch it
// asked, and each person message that answers a batch carries one Answer per question. Messages written before the
// questions were kept with them are read back from their text.
func historyOf(stored []message) []Message {
	out := make([]Message, 0, len(stored))
	var asked []Question
	for _, m := range stored {
		h := Message{From: m.From, Text: m.Text, Turn: m.Turn, Images: append([]ImageAttachment(nil), m.Images...)}
		if m.From == "person" {
			h.Answers = parseAnswers(m.Text, asked, len(m.Images) == 0)
			asked = nil
		} else {
			h.Questions = m.Questions
			if len(h.Questions) == 0 {
				h.Questions = wallQuestions(m.Text, m.Turn)
			}
			asked = h.Questions
		}
		out = append(out, h)
	}
	return out
}

// wallQuestions reads the numbered "To start, I still need:" list of a factory message that predates stored questions.
func wallQuestions(text string, turn int) []Question {
	_, wall, found := strings.Cut(text, wallHeading)
	if !found {
		return nil
	}
	var qs []Question
	for _, line := range strings.Split(wall, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			if len(qs) > 0 {
				break
			}
			continue
		}
		m := wallLineRe.FindStringSubmatch(line)
		if m == nil {
			break
		}
		q := Question{ID: questionID(turn, len(qs)), Text: m[1]}
		if text, rec, ok := strings.Cut(m[1], suggestionSep); ok {
			q.Text, q.Recommended = strings.TrimSpace(text), strings.TrimSpace(rec)
		}
		qs = append(qs, q)
	}
	return qs
}

// parseAnswers reads a person message against the batch it answers. A message of numbered "Answer:" blocks answers
// the questions its blocks name; a plain reply to a batch of exactly one question answers that question when
// plainSingle is set. Anything else (a free reply, "yes") is not a batch answer and returns nil.
func parseAnswers(text string, asked []Question, plainSingle bool) []GivenAnswer {
	if len(asked) == 0 {
		return nil
	}
	text = strings.TrimSpace(text)
	spans := batchBlockRe.FindAllStringSubmatchIndex(text, -1)
	if len(spans) == 0 || spans[0][0] != 0 {
		if plainSingle && len(asked) == 1 && text != "" {
			return []GivenAnswer{answerTo(asked[0], text)}
		}
		return nil
	}
	var out []GivenAnswer
	for i, sp := range spans {
		end := len(text)
		if i+1 < len(spans) {
			end = spans[i+1][0]
		}
		question, answer := text[sp[2]:sp[3]], strings.TrimSpace(text[sp[1]:end])
		a := GivenAnswer{Question: question, Answer: answer}
		for _, q := range asked {
			if sameQuestion(q.Text, question) {
				a = answerTo(q, answer)
				break
			}
		}
		out = append(out, a)
	}
	return out
}

func answerTo(q Question, answer string) GivenAnswer {
	return GivenAnswer{ID: q.ID, MustHave: q.MustHave, Question: q.Text, Answer: answer}
}

func sameQuestion(asked, answered string) bool {
	asked, answered = normalize(asked), normalize(answered)
	return asked == answered || strings.HasPrefix(asked, answered) || strings.HasPrefix(answered, asked)
}
