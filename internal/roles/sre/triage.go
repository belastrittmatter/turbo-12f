package sre

import (
	"errors"
	"fmt"
	"strings"
	"time"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/readonlysession"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/schema"
)

const (
	ProductDefect  = "product-defect"
	PlatformOutage = "platform-outage"
	Noise          = "noise"
)

const TriagePrompt = "prompts/sre-triage.md"

type Triaged struct {
	Class, Reason, Summary string
	Decision               record.Ref
}

type TriageSpec struct {
	Home       record.Home
	Request    string
	Report     record.RoleReport
	Worktree   string
	LastDeploy string
	Options    readonlysession.Options
}

func Triage(s TriageSpec) (Triaged, error) {
	prompt, err := factory.Files.ReadFile(TriagePrompt)
	if err != nil {
		return Triaged{}, err
	}
	var b strings.Builder
	b.Write(prompt)
	b.WriteString("\n## The alert\n\n")
	for _, d := range s.Report.Did {
		b.WriteString("- " + d + "\n")
	}
	for _, f := range s.Report.Findings {
		fmt.Fprintf(&b, "- [%s] %s\n", f.Severity, f.Message)
	}
	for _, n := range s.Report.NotDone {
		b.WriteString("- " + n + "\n")
	}
	fmt.Fprintf(&b, "\nThe window ran from %s to %s.\n", s.Report.Started.Format(time.RFC3339), s.Report.Ended.Format(time.RFC3339))
	if s.LastDeploy != "" {
		b.WriteString("The last deploy before it: " + s.LastDeploy + "\n")
	} else {
		b.WriteString("No deploy is known before it.\n")
	}
	var answer Triaged
	o := s.Options
	o.NoCommands = true
	_, accepted, _, err := readonlysession.Run(readonlysession.Spec{
		Home: s.Home, Request: s.Request, Worktree: s.Worktree, Role: "sre-triage", ReportRole: Role, Step: "triage", ID: time.Now().UTC().Format("20060102T150405"),
		Prompt: b.String(), Tool: "triage", Description: "Sort the alert: its class, why, and a plain summary. Call it once.",
		Args: schema.Object(map[string]any{
			"class":   schema.Enum(ProductDefect, PlatformOutage, Noise),
			"reason":  schema.String(),
			"summary": schema.String(),
		}, "class", "reason", "summary"),
		Check: func(args map[string]any) string {
			answer.Class, _ = args["class"].(string)
			answer.Reason, _ = args["reason"].(string)
			answer.Summary, _ = args["summary"].(string)
			if strings.TrimSpace(answer.Reason) == "" || strings.TrimSpace(answer.Summary) == "" {
				return "give a reason that cites the evidence and a plain summary"
			}
			return ""
		},
	}, o)
	if err != nil {
		return Triaged{}, err
	}
	if !accepted {
		return Triaged{}, errors.New("the triage agent gave no answer; the alert stays open for an Operator")
	}
	answer.Decision, err = s.Home.WriteDecision(record.Decision{Request: s.Request, Kind: "sre-triage", Question: "What is this alert?",
		Options: []string{ProductDefect, PlatformOutage, Noise}, Choice: answer.Class, Reason: answer.Reason, By: "factory:" + Role})
	return answer, err
}
