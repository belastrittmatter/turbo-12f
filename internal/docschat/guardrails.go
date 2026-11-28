package docschat

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"strings"
	"unicode/utf8"

	factory "github.com/huyle-gradion/turbo-12f/assets"
)

const (
	PromptFile    = "prompts/docs-chat.md"
	MaxQuoteRunes = 280
)

var closingTagRe = regexp.MustCompile(`(?i)</(user_question|history|docs|current_page|toc|turn)\b`)

var replySchemaRaw = json.RawMessage(`{"type":"object","properties":{"status":{"type":"string","enum":["answered","out_of_scope","not_in_docs"]},"answer":{"type":"string"},"citations":{"type":"array","items":{"type":"object","properties":{"url":{"type":"string"},"heading":{"type":"string"},"quote":{"type":"string"}},"required":["url","heading","quote"]}}},"required":["status","answer","citations"]}`)

func ValidateRequest(req Request) (Request, error) {
	q := strings.TrimSpace(req.Question)
	if q == "" {
		return Request{}, errors.New("question is required")
	}
	if utf8.RuneCountInString(q) > MaxQuestionRunes {
		return Request{}, fmt.Errorf("question exceeds %d characters", MaxQuestionRunes)
	}
	history := make([]Turn, 0, len(req.History))
	for _, t := range req.History {
		if t.Role != RoleUser && t.Role != RoleAssistant {
			return Request{}, fmt.Errorf("invalid history role %q", t.Role)
		}
		c := strings.TrimSpace(t.Content)
		if c == "" {
			continue
		}
		history = append(history, Turn{
			Role:    t.Role,
			Content: truncateRunes(c, MaxTurnRunes),
		})
	}
	if len(history) > MaxHistoryTurns {
		history = history[len(history)-MaxHistoryTurns:]
	}
	return Request{
		Question:    q,
		CurrentPage: NormalizeDocURL(req.CurrentPage),
		History:     history,
	}, nil
}

func SchemaJSON() string {
	return string(replySchemaRaw)
}

func BuildPrompt(corpus *Corpus, req Request, pages []Page) (string, error) {
	sys, err := fs.ReadFile(factory.Files, PromptFile)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", PromptFile, err)
	}
	var b strings.Builder
	b.WriteString(strings.TrimSpace(string(sys)))
	b.WriteString("\n\n")
	if corpus != nil && corpus.TOC != "" {
		b.WriteString("<toc>\n")
		b.WriteString(corpus.TOC)
		b.WriteString("\n</toc>\n\n")
	}
	b.WriteString("<docs>\n")
	for i, p := range pages {
		if i > 0 {
			b.WriteString("\n\n---\n\n")
		}
		b.WriteString(p.formatted())
	}
	b.WriteString("\n</docs>\n\n")
	if req.CurrentPage != "" {
		b.WriteString("<current_page>\n")
		b.WriteString(req.CurrentPage)
		b.WriteString("\n</current_page>\n\n")
	}
	if len(req.History) > 0 {
		b.WriteString("<history>\n")
		for _, t := range req.History {
			fmt.Fprintf(&b, "<turn role=%q>\n%s\n</turn>\n", t.Role, escapeDelimiters(t.Content))
		}
		b.WriteString("</history>\n\n")
	}
	b.WriteString("<user_question>\n")
	b.WriteString(escapeDelimiters(req.Question))
	b.WriteString("\n</user_question>\n")
	return b.String(), nil
}

func VerifyReply(raw string, corpus *Corpus) (Reply, error) {
	cleaned := stripCodeFence(raw)
	if cleaned == "" {
		return Reply{}, errors.New("empty model response")
	}
	var parsed struct {
		Status    Status     `json:"status"`
		Answer    string     `json:"answer"`
		Citations []Citation `json:"citations"`
	}
	dec := json.NewDecoder(strings.NewReader(cleaned))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&parsed); err != nil {
		return Reply{}, fmt.Errorf("invalid reply JSON: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Reply{}, errors.New("trailing data in reply JSON")
	}
	switch parsed.Status {
	case StatusAnswered, StatusOutOfScope, StatusNotInDocs:
	default:
		return Reply{}, fmt.Errorf("invalid status %q", parsed.Status)
	}

	answer := strings.TrimSpace(parsed.Answer)
	verified := make([]Citation, 0, len(parsed.Citations))
	seen := make(map[string]bool, len(parsed.Citations))
	for _, c := range parsed.Citations {
		normURL, fallbackTitle, ok := corpus.ResolveCitation(c.URL)
		if !ok || seen[normURL] {
			continue
		}
		seen[normURL] = true
		heading := strings.TrimSpace(c.Heading)
		if heading == "" {
			heading = fallbackTitle
		}
		verified = append(verified, Citation{
			URL:     normURL,
			Heading: heading,
			Quote:   truncateRunes(strings.TrimSpace(c.Quote), MaxQuoteRunes),
		})
	}

	status := parsed.Status
	switch status {
	case StatusOutOfScope:
		verified = []Citation{}
		if answer == "" {
			answer = "I can only answer questions about the turbo-12f documentation."
		}
	case StatusAnswered:
		if len(verified) == 0 || answer == "" {
			status = StatusNotInDocs
			verified = []Citation{}
			answer = "I could not verify a matching section in the turbo-12f documentation for that question."
		}
	case StatusNotInDocs:
		if answer == "" {
			answer = "I could not verify an answer to that question in the turbo-12f documentation."
		}
	}

	return Reply{
		Status:    status,
		Answer:    answer,
		Citations: verified,
	}, nil
}

func stripCodeFence(raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	nl := strings.IndexByte(s, '\n')
	if nl < 0 {
		return s
	}
	inner := s[nl+1:]
	if idx := strings.LastIndex(inner, "\n```"); idx >= 0 && strings.TrimSpace(inner[idx+4:]) == "" {
		inner = inner[:idx]
	} else if trimmed, ok := strings.CutSuffix(strings.TrimSpace(inner), "```"); ok {
		inner = trimmed
	}
	return strings.TrimSpace(inner)
}

func escapeDelimiters(s string) string {
	return closingTagRe.ReplaceAllString(s, "&lt;/$1")
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	n := 0
	for i := range s {
		if n == max {
			return s[:i]
		}
		n++
	}
	return s
}
