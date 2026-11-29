package spec

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

func LoadAt(repo, rev, id string) (Change, error) {
	dir, err := os.MkdirTemp("", "t12-change-")
	if err != nil {
		return Change{}, err
	}
	defer os.RemoveAll(dir)
	commit, err := gitio.Exec.RevParse(repo, rev)
	if err != nil {
		return Change{}, err
	}
	checkout := filepath.Join(dir, "checkout")
	remove, err := gitio.Exec.DetachedCheckout(repo, checkout, commit)
	if err != nil {
		return Change{}, err
	}
	defer remove()
	return Load(checkout, id)
}

func Load(repoDir, id string) (Change, error) {
	if !ValidID(id) {
		return Change{}, fmt.Errorf("change id %q is not lower-case words joined by dashes", id)
	}
	return LoadDir(filepath.Join(repoDir, filepath.FromSlash(ChangeDir(id))), id)
}

func LoadDir(dir, id string) (Change, error) {
	return LoadFrom(func(name string) (string, error) {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		return string(b), err
	}, id)
}

// LoadFrom reads a change through read, which returns a file of the change by its slash-separated name and reports a
// file that is not there as an error that os.IsNotExist accepts.
func LoadFrom(read func(name string) (string, error), id string) (Change, error) {
	proposal, err := read("proposal.md")
	if err != nil {
		return Change{}, fmt.Errorf("change %s: %v", id, err)
	}
	c, capNames, err := parseProposal(proposal)
	if err != nil {
		return Change{}, fmt.Errorf("change %s: proposal.md: %v", id, err)
	}
	if c.ID != id {
		return Change{}, fmt.Errorf("change %s: proposal.md names change %q", id, c.ID)
	}
	for _, name := range capNames {
		text, err := read("specs/" + name + "/spec.md")
		if err != nil {
			return Change{}, fmt.Errorf("change %s: %v", id, err)
		}
		cp, err := parseCapability(name, text)
		if err != nil {
			return Change{}, fmt.Errorf("change %s: specs/%s/spec.md: %v", id, name, err)
		}
		c.Capabilities = append(c.Capabilities, cp)
	}
	if text, err := read("glossary.md"); err == nil {
		c.Glossary = parseGlossary(text)
	} else if !os.IsNotExist(err) {
		return Change{}, err
	}
	if text, err := read("decisions.md"); err == nil {
		if c.Decisions, err = parseDecisions(text); err != nil {
			return Change{}, fmt.Errorf("change %s: decisions.md: %v", id, err)
		}
	} else if !os.IsNotExist(err) {
		return Change{}, err
	}
	if text, err := read("design.md"); err == nil {
		c.Design = strings.TrimSpace(text)
	} else if !os.IsNotExist(err) {
		return Change{}, err
	}
	if text, err := read("attachments.json"); err == nil {
		if err := json.Unmarshal([]byte(text), &c.Attachments); err != nil {
			return Change{}, fmt.Errorf("change %s: attachments.json: %v", id, err)
		}
	} else if !os.IsNotExist(err) {
		return Change{}, err
	}
	return c, nil
}

func sections(text string) (title string, body map[string][]string) {
	body = map[string][]string{}
	cur := ""
	for line := range strings.SplitSeq(text, "\n") {
		switch {
		case strings.HasPrefix(line, "# ") && title == "":
			title = strings.TrimSpace(line[2:])
		case strings.HasPrefix(line, "## "):
			cur = strings.TrimSpace(line[3:])
			body[cur] = nil
		default:
			body[cur] = append(body[cur], line)
		}
	}
	return title, body
}

func joinTrim(lines []string) string { return strings.TrimSpace(strings.Join(lines, "\n")) }

var (
	changeLine = regexp.MustCompile("^- \\*\\*Change:\\*\\* (.+)$")
	// Proposals written before the project rename say Product and Existing product; they live in git and are not rewritten.
	projectLine         = regexp.MustCompile(`^- \*\*(?:Project|Product):\*\* (.+)$`)
	repositoryLine      = regexp.MustCompile(`^- \*\*Repository:\*\* (.+)$`)
	existingProjectLine = regexp.MustCompile(`^- \*\*Existing (?:project|product):\*\* (.+)$`)
	buildsLine          = regexp.MustCompile(`^- \*\*Builds on:\*\* (.+)$`)
	backtickRe          = regexp.MustCompile("^- `([^`]+)`$")
	mustHaveRe          = regexp.MustCompile(`^- \*\*(.+?):\*\*(?: (.*))?$`)
	wordsRe             = regexp.MustCompile(`^  - Your words: "(.*)"$`)
)

func parseProposal(text string) (Change, []string, error) {
	title, body := sections(text)
	c := Change{Title: title}
	for _, line := range body[""] {
		if m := changeLine.FindStringSubmatch(line); m != nil {
			c.ID = m[1]
		}
		if m := projectLine.FindStringSubmatch(line); m != nil {
			c.Project = m[1]
		}
		if m := repositoryLine.FindStringSubmatch(line); m != nil {
			c.Repository = strings.TrimSpace(m[1])
		}
		if m := existingProjectLine.FindStringSubmatch(line); m != nil {
			c.ExistingProject = strings.EqualFold(strings.TrimSpace(m[1]), "yes")
		}
		if m := buildsLine.FindStringSubmatch(line); m != nil {
			for id := range strings.SplitSeq(m[1], ",") {
				if id = strings.TrimSpace(id); id != "" {
					c.BuildsOn = append(c.BuildsOn, id)
				}
			}
		}
	}
	if c.ID == "" {
		return c, nil, fmt.Errorf("no Change line")
	}
	var req []string
	for _, line := range body["Request"] {
		line = strings.TrimPrefix(line, ">")
		req = append(req, strings.TrimPrefix(line, " "))
	}
	c.Request = joinTrim(req)
	c.Why = joinTrim(body["Why"])
	var caps []string
	for _, line := range body["Capabilities"] {
		if m := backtickRe.FindStringSubmatch(line); m != nil {
			caps = append(caps, m[1])
		}
	}
	label := map[string]string{}
	for k, l := range MustHaveLabels {
		label[l] = k
	}
	lines := append(body[mustHavesHeading], body[fiveMustHavesHeading]...)
	for i := range lines {
		m := mustHaveRe.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		key, ok := label[m[1]]
		if !ok {
			continue
		}
		mh := MustHave{}
		if m[2] != notGiven {
			mh.Text = m[2]
			if i+1 < len(lines) {
				if q := wordsRe.FindStringSubmatch(lines[i+1]); q != nil {
					mh.Quote = q[1]
				}
			}
		}
		c.MustHaves.Set(key, mh)
	}
	return c, caps, nil
}

var (
	storyRe    = regexp.MustCompile(`^\*\*User story:\*\* (.*)$`)
	reqHeadRe  = regexp.MustCompile(`^### Requirement: (.*)$`)
	scenHeadRe = regexp.MustCompile(`^#### Scenario: (.*)$`)
	clauseRe   = regexp.MustCompile(`^- \*\*(GIVEN|WHEN|THEN|AND)\*\* (.*)$`)
	metaRe     = regexp.MustCompile(`^\*\*(.+?):\*\* (.*)$`)
)

func parseCapability(name, text string) (Capability, error) {
	cp := Capability{Name: name}
	var req *Requirement
	var scen *Scenario
	var textLines []string
	var clause string
	flush := func() {
		if req != nil {
			req.Text = oneLine(strings.Join(textLines, " "))
			cp.Requirements = append(cp.Requirements, *req)
		}
		req, scen, textLines = nil, nil, nil
	}
	for n, line := range strings.Split(text, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if m := storyRe.FindStringSubmatch(line); m != nil && req == nil {
			cp.Story = m[1]
			continue
		}
		if strings.HasPrefix(line, "**Task:**") && req == nil {
			for part := range strings.SplitSeq(line, " | ") {
				m := metaRe.FindStringSubmatch(strings.TrimSpace(part))
				switch {
				case m == nil:
				case m[1] == "Task":
					cp.Type = strings.TrimSpace(m[2])
				case m[1] == "Severity":
					cp.Severity = strings.TrimSpace(m[2])
				case m[1] == "Depends on":
					for d := range strings.SplitSeq(m[2], ",") {
						if d = strings.TrimSpace(d); d != "" {
							cp.DependsOn = append(cp.DependsOn, d)
						}
					}
				}
			}
			continue
		}
		if m := reqHeadRe.FindStringSubmatch(line); m != nil {
			flush()
			req = &Requirement{Title: m[1]}
			continue
		}
		if req == nil {
			continue
		}
		if m := scenHeadRe.FindStringSubmatch(line); m != nil {
			req.Scenarios = append(req.Scenarios, Scenario{Name: m[1]})
			scen = &req.Scenarios[len(req.Scenarios)-1]
			clause = ""
			continue
		}
		if m := clauseRe.FindStringSubmatch(line); m != nil {
			if scen == nil {
				return cp, fmt.Errorf("line %d: %s outside a scenario", n+1, m[1])
			}
			if m[1] != "AND" {
				clause = m[1]
			}
			switch clause {
			case "GIVEN":
				scen.Given = append(scen.Given, m[2])
			case "WHEN":
				scen.When = append(scen.When, m[2])
			case "THEN":
				scen.Then = append(scen.Then, m[2])
			default:
				return cp, fmt.Errorf("line %d: AND before GIVEN, WHEN or THEN", n+1)
			}
			continue
		}
		if strings.HasPrefix(line, "**Id:**") {
			if scen != nil {
				for part := range strings.SplitSeq(line, " | ") {
					m := metaRe.FindStringSubmatch(strings.TrimSpace(part))
					switch {
					case m == nil:
					case m[1] == "Id":
						scen.ID = strings.TrimSpace(m[2])
					case m[1] == "Read-only":
						scen.ReadOnly = strings.TrimSpace(m[2]) == "yes"
					case m[1] == "Error case":
						scen.Error = strings.TrimSpace(m[2]) == "yes"
					}
				}
			} else {
				for part := range strings.SplitSeq(line, " | ") {
					m := metaRe.FindStringSubmatch(strings.TrimSpace(part))
					if m == nil {
						continue
					}
					switch m[1] {
					case "Id":
						req.ID = m[2]
					case "Priority":
						req.Priority = Priority(m[2])
					case "Source":
						req.Source = Source(m[2])
					case "Decision":
						req.Decision = m[2]
					case "Turn":
						req.Turn, _ = strconv.Atoi(strings.TrimSpace(m[2]))
					case "Keeps":
						req.Keeps = strings.TrimSpace(m[2]) == "existing behavior"
					}
				}
			}
			continue
		}
		if scen == nil && strings.TrimSpace(line) != "" {
			textLines = append(textLines, line)
		}
	}
	flush()
	return cp, nil
}

var termRe = regexp.MustCompile("^- \\*\\*(.+?)\\*\\*(?: \\(screen `([^`]+)`\\))?: (.*)$")

func parseGlossary(text string) []Term {
	var out []Term
	for line := range strings.SplitSeq(text, "\n") {
		if m := termRe.FindStringSubmatch(strings.TrimRight(line, " \r")); m != nil {
			out = append(out, Term{Term: m[1], Screen: m[2], Meaning: m[3]})
		}
	}
	return out
}

var decisionHeadRe = regexp.MustCompile(`^## ([^:]+): (.*)$`)

func parseDecisions(text string) ([]Decision, error) {
	var out []Decision
	var d *Decision
	inOptions := false
	flush := func() {
		if d != nil {
			out = append(out, *d)
		}
		d = nil
	}
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if m := decisionHeadRe.FindStringSubmatch(line); m != nil {
			flush()
			d = &Decision{ID: m[1], Question: m[2]}
			inOptions = false
			continue
		}
		if d == nil {
			continue
		}
		if inOptions && strings.HasPrefix(line, "  - ") {
			d.Options = append(d.Options, strings.TrimPrefix(line, "  - "))
			continue
		}
		inOptions = false
		m := mustHaveRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		switch m[1] {
		case "Source":
			d.Source = Source(m[2])
		case "Choice":
			d.Choice = m[2]
		case "Options":
			inOptions = true
		case "Reason":
			d.Reason = m[2]
		case "Changeable":
			d.Changeable = m[2] == "yes"
		}
	}
	flush()
	return out, nil
}
