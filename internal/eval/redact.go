package eval

import (
	"regexp"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/analyzer"
	"github.com/huyle-gradion/turbo-12f/internal/roles/codereview"
	"github.com/huyle-gradion/turbo-12f/internal/spec"
)

var (
	githubTokenRe  = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9_]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`)
	skKeyRe        = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{16,}\b`)
	awsKeyRe       = regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)
	googleKeyRe    = regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{20,}\b`)
	pemBlockRe     = regexp.MustCompile(`(?s)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?-----END [A-Z0-9 ]*PRIVATE KEY-----`)
	authHeaderRe   = regexp.MustCompile(`(?i)\b(Bearer|Basic)\s+[A-Za-z0-9._+/=-]{8,}`)
	envSecretRe    = regexp.MustCompile(`(?i)\b([A-Z0-9_]*(?:SECRET|TOKEN|PASSWORD|PASSWD|API_KEY|AUTH_KEY|PRIVATE_KEY)[A-Z0-9_]*)\s*([:=])\s*("[^"\r\n]+"|'[^'\r\n]+'|[^\s,;]+)`)
	macHomeRe      = regexp.MustCompile(`/Users/[A-Za-z0-9._-]+`)
	linuxHomeRe    = regexp.MustCompile(`/home/[A-Za-z0-9._-]+`)
	winHomeRe      = regexp.MustCompile(`C:\\Users\\[A-Za-z0-9._-]+`)
	varFoldersRe   = regexp.MustCompile(`(?:/private)?/var/folders/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+/[A-Za-z0-9._-]+`)
	tmpScratchRe   = regexp.MustCompile(`/tmp/[A-Za-z0-9._-]+`)
)

func Redact(s string) string {
	if s == "" {
		return ""
	}
	s = pemBlockRe.ReplaceAllString(s, "-----BEGIN PRIVATE KEY-----\n<REDACTED_PRIVATE_KEY>\n-----END PRIVATE KEY-----")
	s = githubTokenRe.ReplaceAllString(s, "<REDACTED_GITHUB_TOKEN>")
	s = skKeyRe.ReplaceAllString(s, "<REDACTED_API_KEY>")
	s = awsKeyRe.ReplaceAllString(s, "<REDACTED_AWS_KEY>")
	s = googleKeyRe.ReplaceAllString(s, "<REDACTED_GOOGLE_KEY>")
	s = authHeaderRe.ReplaceAllString(s, "$1 <REDACTED_TOKEN>")
	s = envSecretRe.ReplaceAllStringFunc(s, func(match string) string {
		parts := envSecretRe.FindStringSubmatch(match)
		if len(parts) != 4 {
			return match
		}
		key, sep, val := parts[1], parts[2], parts[3]
		trimmed := strings.Trim(val, `"'`)
		if trimmed == "" || strings.HasPrefix(trimmed, "<REDACTED") || trimmed == "true" || trimmed == "false" {
			return match
		}
		if strings.HasPrefix(val, `"`) && strings.HasSuffix(val, `"`) {
			return key + sep + `"<REDACTED>"`
		}
		if strings.HasPrefix(val, `'`) && strings.HasSuffix(val, `'`) {
			return key + sep + `'<REDACTED>'`
		}
		return key + sep + "<REDACTED>"
	})
	s = varFoldersRe.ReplaceAllString(s, "<SCRATCH_DIR>")
	s = macHomeRe.ReplaceAllString(s, "/Users/<USER>")
	s = linuxHomeRe.ReplaceAllString(s, "/home/<USER>")
	s = winHomeRe.ReplaceAllString(s, `C:\Users\<USER>`)
	s = tmpScratchRe.ReplaceAllString(s, "/tmp/<SCRATCH>")
	return s
}

func RedactCase(c EvalCase) EvalCase {
	c.ID = Redact(c.ID)
	c.Title = Redact(c.Title)
	c.SourceIncident = Redact(c.SourceIncident)
	c.Spec = Redact(c.Spec)
	c.Diff = Redact(c.Diff)
	c.Stack = Redact(c.Stack)
	c.Step = Redact(c.Step)
	c.ScopeNotes = Redact(c.ScopeNotes)
	c.TaskTitle = Redact(c.TaskTitle)
	c.Living = Redact(c.Living)
	c.ServeURL = Redact(c.ServeURL)

	c.BaseFiles = redactStringMap(c.BaseFiles)
	c.Files = redactStringMap(c.Files)
	c.PlanTests = redactStringSlice(c.PlanTests)
	c.RiskTags = redactStringSlice(c.RiskTags)
	c.Criteria = redactStringSlice(c.Criteria)
	c.Rules = redactStringSlice(c.Rules)
	c.Routes = redactStringSlice(c.Routes)
	c.Static = redactStringSlice(c.Static)
	c.Earlier = redactStringSlice(c.Earlier)
	c.Serve = redactStringSlice(c.Serve)
	c.Prior = redactRecordFindings(c.Prior)
	c.Findings = redactRecordFindings(c.Findings)

	if len(c.PlanFiles) > 0 {
		pf := make([]codereview.PlanFile, len(c.PlanFiles))
		for i, f := range c.PlanFiles {
			pf[i] = codereview.PlanFile{Path: Redact(f.Path), Why: Redact(f.Why)}
		}
		c.PlanFiles = pf
	}
	if c.Plan != nil {
		c.Plan = redactPlan(c.Plan)
	}
	if c.Change != nil {
		ch := redactChange(*c.Change)
		c.Change = &ch
	}
	c.Expectation = redactExpectation(c.Expectation)
	return c
}

func redactStringMap(in map[string]string) map[string]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[Redact(k)] = Redact(v)
	}
	return out
}

func redactStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = Redact(s)
	}
	return out
}

func redactRecordFindings(in []record.Finding) []record.Finding {
	if len(in) == 0 {
		return nil
	}
	out := make([]record.Finding, len(in))
	for i, f := range in {
		f.ID = Redact(f.ID)
		f.Rule = Redact(f.Rule)
		f.Severity = Redact(f.Severity)
		f.Path = Redact(f.Path)
		f.Message = Redact(f.Message)
		out[i] = f
	}
	return out
}

func redactPlan(in *analyzer.Plan) *analyzer.Plan {
	p := *in
	p.RootCause = Redact(p.RootCause)
	p.Approach = Redact(p.Approach)
	p.SizeWaiver = Redact(p.SizeWaiver)
	p.Evidence = redactStringSlice(p.Evidence)
	p.Screens = redactStringSlice(p.Screens)
	p.RiskTags = redactStringSlice(p.RiskTags)
	if len(p.Files) > 0 {
		p.Files = append([]analyzer.FileChange(nil), p.Files...)
		for i := range p.Files {
			p.Files[i].Path = Redact(p.Files[i].Path)
			p.Files[i].Why = Redact(p.Files[i].Why)
		}
	}
	if len(p.TestChanges) > 0 {
		p.TestChanges = append([]analyzer.TestChange(nil), p.TestChanges...)
		for i := range p.TestChanges {
			p.TestChanges[i].Path = Redact(p.TestChanges[i].Path)
			p.TestChanges[i].Why = Redact(p.TestChanges[i].Why)
		}
	}
	if len(p.Split) > 0 {
		p.Split = append([]analyzer.Part(nil), p.Split...)
		for i := range p.Split {
			p.Split[i].Title = Redact(p.Split[i].Title)
			p.Split[i].Notes = Redact(p.Split[i].Notes)
			p.Split[i].Criteria = redactStringSlice(p.Split[i].Criteria)
		}
	}
	return &p
}

func redactChange(c spec.Change) spec.Change {
	c.ID = Redact(c.ID)
	c.Title = Redact(c.Title)
	c.Product = Redact(c.Product)
	c.Repository = Redact(c.Repository)
	c.Request = Redact(c.Request)
	c.Why = Redact(c.Why)
	c.Design = Redact(c.Design)
	c.MustHaves.Goal = redactMustHave(c.MustHaves.Goal)
	c.MustHaves.Users = redactMustHave(c.MustHaves.Users)
	c.MustHaves.Pages = redactMustHave(c.MustHaves.Pages)
	c.MustHaves.CoreJourney = redactMustHave(c.MustHaves.CoreJourney)
	c.MustHaves.Look = redactMustHave(c.MustHaves.Look)
	c.MustHaves.OutOfScope = redactMustHave(c.MustHaves.OutOfScope)
	if len(c.Capabilities) > 0 {
		caps := make([]spec.Capability, len(c.Capabilities))
		for i, cp := range c.Capabilities {
			cp.Name = Redact(cp.Name)
			cp.Story = Redact(cp.Story)
			reqs := make([]spec.Requirement, len(cp.Requirements))
			for j, r := range cp.Requirements {
				r.Title = Redact(r.Title)
				r.Text = Redact(r.Text)
				scens := make([]spec.Scenario, len(r.Scenarios))
				for k, s := range r.Scenarios {
					s.Name = Redact(s.Name)
					s.Given = redactStringSlice(s.Given)
					s.When = redactStringSlice(s.When)
					s.Then = redactStringSlice(s.Then)
					scens[k] = s
				}
				r.Scenarios = scens
				reqs[j] = r
			}
			cp.Requirements = reqs
			caps[i] = cp
		}
		c.Capabilities = caps
	}
	return c
}

func redactMustHave(m spec.MustHave) spec.MustHave {
	return spec.MustHave{Text: Redact(m.Text), Quote: Redact(m.Quote)}
}

func redactExpectation(e Expectation) Expectation {
	e.ExpectedVerdict = Redact(e.ExpectedVerdict)
	e.ExpectedRoute = Redact(e.ExpectedRoute)
	if len(e.MustCatch) > 0 {
		out := make([]FindingMatcher, len(e.MustCatch))
		for i, m := range e.MustCatch {
			out[i] = FindingMatcher{
				Rule:     Redact(m.Rule),
				Severity: Redact(m.Severity),
				Path:     Redact(m.Path),
				Message:  Redact(m.Message),
			}
		}
		e.MustCatch = out
	}
	if len(e.MustNotCatch) > 0 {
		out := make([]FindingMatcher, len(e.MustNotCatch))
		for i, m := range e.MustNotCatch {
			out[i] = FindingMatcher{
				Rule:     Redact(m.Rule),
				Severity: Redact(m.Severity),
				Path:     Redact(m.Path),
				Message:  Redact(m.Message),
			}
		}
		e.MustNotCatch = out
	}
	return e
}
