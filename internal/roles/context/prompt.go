package rolecontext

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/imginput"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

func imageFallbackTitle(imgs []imginput.Input) string {
	if len(imgs) == 1 {
		return snippet("Image request: "+imgs[0].Name, 80)
	}
	return snippet(fmt.Sprintf("Image request (%d images): %s", len(imgs), imgs[0].Name), 80)
}

func eventImages(imgs []ImageAttachment) []map[string]any {
	out := make([]map[string]any, len(imgs))
	for i, im := range imgs {
		out[i] = map[string]any{
			"name":      im.Name,
			"mime_type": im.MIMEType,
			"ref": map[string]any{
				"path":   im.Ref.Path,
				"sha256": im.Ref.SHA256,
				"bytes":  im.Ref.Bytes,
			},
		}
	}
	return out
}

func attachmentSummary(imgs []ImageAttachment) string {
	if len(imgs) == 0 {
		return ""
	}
	parts := make([]string, len(imgs))
	for i, im := range imgs {
		parts[i] = fmt.Sprintf("%s (%s, artifact %s)", im.Name, im.MIMEType, im.Ref.Path)
	}
	return "[Attached images: " + strings.Join(parts, "; ") + "]"
}

func loadTurnImages(home record.Home, req string, atts []ImageAttachment) ([]omprpc.Image, error) {
	if len(atts) == 0 {
		return nil, nil
	}
	out := make([]omprpc.Image, 0, len(atts))
	for _, att := range atts {
		data, err := home.ReadBlob(req, att.Ref)
		if err != nil {
			return nil, fmt.Errorf("read attached image %q: %w", att.Name, err)
		}
		out = append(out, omprpc.Image{
			Name:     att.Name,
			MIMEType: att.MIMEType,
			Data:     data,
		})
	}
	return out, nil
}

func allAttachments(st *state) []spec.Attachment {
	var out []spec.Attachment
	for _, m := range st.Messages {
		if m.From != "person" {
			continue
		}
		for _, im := range m.Images {
			out = append(out, spec.Attachment{
				Name:     im.Name,
				MIMEType: im.MIMEType,
				Path:     im.Ref.Path,
				SHA256:   im.Ref.SHA256,
				Bytes:    im.Ref.Bytes,
				Turn:     m.Turn,
			})
		}
	}
	return out
}

func conversationOf(st *state) (thisTurn, request, words string, activeImgs []ImageAttachment) {
	var now, all []string
	for i, m := range st.Messages {
		if m.From != "person" {
			continue
		}
		msgText := m.Text
		summary := attachmentSummary(m.Images)
		if summary != "" {
			if msgText != "" {
				msgText += "\n" + summary
			} else {
				msgText = summary
			}
		}
		if request == "" {
			request = msgText
		}
		all = append(all, msgText)
		last := true
		for _, later := range st.Messages[i+1:] {
			if later.From != "person" {
				last = false
			}
		}
		if last {
			now = append(now, msgText)
			activeImgs = append(activeImgs, m.Images...)
		}
	}
	return strings.Join(now, "\n"), request, strings.Join(all, "\n"), activeImgs
}

func snippet(s string, max int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > max {
		return string(r[:max-3]) + "..."
	}
	return string(r)
}

func buildPrompt(st *state, cat loadedCatalogue, thisTurn string, handedBack bool, kinds string, pinned []MockComment, redrawNeeded bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Turn %d of the conversation. Answer by calling %s once.\n", st.Turns, ToolName)
	lastFactory := -1
	for i, m := range st.Messages {
		if m.From != "person" {
			lastFactory = i
		}
	}
	if lastFactory >= 0 {
		b.WriteString("\n## The conversation so far\n\n")
		for _, m := range st.Messages[:lastFactory+1] {
			who := "Person"
			if m.From != "person" {
				who = "You"
			}
			line := m.Text
			if m.From == "person" {
				if summary := attachmentSummary(m.Images); summary != "" {
					if line != "" {
						line += "\n" + summary
					} else {
						line = summary
					}
				}
			}
			fmt.Fprintf(&b, "%s (turn %d): %s\n", who, m.Turn, line)
		}
	}
	fmt.Fprintf(&b, "\n## What the person said this turn\n\n%s\n", thisTurn)
	if handedBack {
		b.WriteString("\nThey handed a decision back to the factory (\"you decide\"). Use the catalogue entry for anything that is not a must-have, and your recommended answer for pages and look; refuse for the other must-haves (and keep asking them with your recommended answer so the person can still say yes to take it). For each open point of the last round, keep the person's answer where they gave one and take your recommended answer as accepted where they did not. Ask no new open point.\n")
	}
	if st.Project != nil {
		b.WriteString(st.Project.prompt())
	}
	if len(st.Issues) > 0 {
		b.WriteString(issuesPromptSection(st))
	}
	b.WriteString("\n## Must-haves so far\n\n")
	for _, k := range spec.MustHaveKeys {
		m := st.MustHaves.Get(k)
		if m.Given() {
			fmt.Fprintf(&b, "- %s: given: %s (their words: %q)\n", k, m.Text, m.Quote)
		} else {
			fmt.Fprintf(&b, "- %s: not given\n", k)
		}
	}
	b.WriteString("\n## The catalogue's recommended answers (start from these; tailor them to this project)\n\n")
	for _, k := range spec.MustHaveKeys {
		if q := cat.stockQuestion(k); q.Recommended != "" {
			fmt.Fprintf(&b, "- %s: %s\n", k, q.Recommended)
		}
	}
	if len(st.Questions) > 0 {
		b.WriteString("\n## Last turn's questions\n\n")
		for _, q := range st.Questions {
			fmt.Fprintf(&b, "- %s: %s", q.MustHave, q.Text)
			if q.Recommended != "" {
				fmt.Fprintf(&b, " (suggested: %s)", q.Recommended)
			}
			b.WriteString("\n")
		}
	}
	if st.Draft != nil {
		raw, _ := json.Marshal(draftChange{
			ID: st.Draft.ID, Title: st.Draft.Title, Project: st.Draft.Project, Why: st.Draft.Why,
			Capabilities: st.Draft.Capabilities, Glossary: st.Draft.Glossary, Design: st.Draft.Design, Integrations: st.Draft.Integrations,
		})
		fmt.Fprintf(&b, "\n## Your earlier draft (change it as needed; keep its ids)\n\n%s\n", raw)
	}
	b.WriteString(mockPrompt(st.MockUI, pinned, redrawNeeded))
	if kinds != "" {
		fmt.Fprintf(&b, "\n## Kinds of project (set project_type)\n\nThis is a new project. The catalogue below is for %s; if another kind fits better, choose it and the factory shows you its catalogue. Each kind says when to choose it; pick the first one, in this order, whose rule the request meets.\n\n%s", st.ProjectType, kinds)
	}
	fmt.Fprintf(&b, "\n## Catalogue entries (id | question | default | other options | reason)\n\n%s", cat.prompt())
	return b.String()
}

func questionHasSuggestion(questions []Question, key string) bool {
	return slices.ContainsFunc(questions, func(q Question) bool {
		return q.MustHave == key && strings.TrimSpace(q.Recommended) != ""
	})
}

func composeMessage(cat loadedCatalogue, agentMessage string, refused []string, questions []Question) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(agentMessage))
	for _, k := range refused {
		stock := cat.stockQuestion(k)
		if questionHasSuggestion(questions, k) {
			fmt.Fprintf(&b, "\n\nI cannot decide \"%s\" for you without your OK. %s Reply yes or use Accept suggestions to take my suggestion below, or tell me what you want instead. Without it the project does not start.", strings.ToLower(spec.MustHaveLabels[k]), stock.Why)
			continue
		}
		fmt.Fprintf(&b, "\n\nI cannot decide \"%s\" for you. %s Without it the project does not start.", strings.ToLower(spec.MustHaveLabels[k]), stock.Why)
	}
	if len(questions) > 0 {
		b.WriteString("\n\nTo start, I still need:")
		suggested := false
		for i, q := range questions {
			fmt.Fprintf(&b, "\n%d. %s", i+1, q.Text)
			if q.Why != "" {
				fmt.Fprintf(&b, " (%s)", q.Why)
			}
			if q.Recommended != "" {
				fmt.Fprintf(&b, " My suggestion: %s", q.Recommended)
				suggested = true
			}
		}
		if suggested {
			b.WriteString("\n\nSay yes to take my suggestions (or use Accept suggestions), or tell me what you want instead.")
		}
	}
	return b.String()
}
