package contextcreator

import (
	"fmt"
	"strconv"
	"strings"
	"text/template"
	"unicode/utf8"

	factory "github.com/huyle-gradion/turbo-12f/assets"
)

const (
	CreatorSystemFile = "prompts/context-creator.md"
	creatorTurnFile   = "prompts/context-creator-turn.md"
	SpecSystemFile    = "prompts/context-spec-writer.md"
	specTurnFile      = "prompts/context-spec-writer-turn.md"
	builderSystemFile = "prompts/context-builder.md"
	builderTurnFile   = "prompts/context-builder-turn.md"
	compareSystemFile = "prompts/context-compare.md"
	compareTurnFile   = "prompts/context-compare-turn.md"
)

const maxFileShown = 64 << 10

func embedded(name string) (string, error) {
	b, err := factory.Files.ReadFile(name)
	if err != nil {
		return "", fmt.Errorf("the factory has no %s: %v", name, err)
	}
	return string(b), nil
}

func render(file string, data any) (string, error) {
	text, err := embedded(file)
	if err != nil {
		return "", err
	}
	t, err := template.New(file).Parse(text)
	if err != nil {
		return "", fmt.Errorf("%s: %v", file, err)
	}
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		return "", fmt.Errorf("%s: %v", file, err)
	}
	return b.String(), nil
}

type turnInput struct {
	FirstRun    bool
	Brief       string
	Index       string
	Transcript  string
	TurnsLeft   int
	Map         string
	Gaps        string
	Problems    string
	BuilderGaps string
	Errors      string
}

type namedText struct{ name, text string }

func fileBlock(files []namedText, dir string) string {
	if len(files) == 0 {
		return "(none)"
	}
	var b strings.Builder
	for _, f := range files {
		b.WriteString("=== " + dir + f.name + " ===\n")
		text := f.text
		if len(text) > maxFileShown {
			text = text[:maxFileShown]
			for len(text) > 0 && !utf8.ValidString(text) {
				text = text[:len(text)-1]
			}
			b.WriteString(text + "\n(cut at 64 KiB)\n\n")
			continue
		}
		b.WriteString(strings.TrimRight(text, "\n") + "\n\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func projectText(has bool, text string) string {
	if !has || strings.TrimSpace(text) == "" {
		return "(none: there is no project frame yet)"
	}
	return strings.TrimRight(text, "\n")
}

func renderTranscript(turns []Turn, from int) string {
	var b strings.Builder
	if from > 1 {
		b.WriteString("(turns 1 to " + strconv.Itoa(from-1) + " are not shown here: read them with read_file, path " + TranscriptPath + ")\n")
	}
	shown := 0
	for _, t := range turns {
		if t.N == 0 || t.Withheld || t.N < from {
			continue
		}
		shown++
		if t.Speaker == SpeakerCreator {
			b.WriteString("[turn " + strconv.Itoa(t.N) + "] CONTEXT CREATOR (" + t.Move + "): " + t.Message + offered(t) + "\n")
		} else {
			b.WriteString("[turn " + strconv.Itoa(t.N) + "] PERSON: " + t.Message + "\n")
		}
	}
	if shown == 0 {
		b.WriteString("(nothing yet)\n")
	}
	return b.String()
}

func gapsText(gaps []BuilderGap) string {
	var b strings.Builder
	for _, g := range gaps {
		fmt.Fprintf(&b, "- %s (%s, %q): %s\n", g.Requirement, g.Spec, g.Name, g.Reason)
	}
	return strings.TrimRight(b.String(), "\n")
}

func errorsText(errs []GateError) string {
	var b strings.Builder
	for _, e := range errs {
		b.WriteString("- " + e.String() + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func problemsText(problems []Problem) string {
	var b strings.Builder
	for _, p := range problems {
		told := "the person has not been told yet; the factory tells them in front of your next message"
		if p.Shown {
			told = "the person has been told"
		}
		fmt.Fprintf(&b, "- %s (%s)\n", p.Text, told)
	}
	return strings.TrimRight(b.String(), "\n")
}

func offered(t Turn) string {
	var b strings.Builder
	if t.Recommended != "" {
		b.WriteString(" [recommended: " + t.Recommended + "]")
	}
	if len(t.Options) > 0 {
		var list []string
		for i, o := range t.Options {
			list = append(list, strconv.Itoa(i+1)+". "+o)
		}
		b.WriteString(" [options: " + strings.Join(list, " | ") + "]")
	}
	return b.String()
}
