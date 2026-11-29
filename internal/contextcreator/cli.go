// Package contextcreator is the factory's Context creator, version 0 (docs/factory/context-creator.md): the
// program `t12-cc` that talks with a person in turns, each turn one omp session that makes a move (capture,
// mirror, ask or confirm), hands over a change folder, checks it with the four gates, and on the opener's
// confirmation writes the change branch and the task files the rest of the factory builds from.
package contextcreator

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/drive"
)

const usage = `usage: t12-cc COMMAND --home DIR [flags]

commands:
  start    --repo PATH --project NAME (--request TEXT | --request-file F | --github OWNER/REPO#N) [--file F ...] [--trunk BRANCH]
  reply    --id ID [--text TEXT]            (the text, or stdin; none: run the step that was cut off again)
  resume   --id ID                          (run the step a paused conversation waits to run)
  chat     (the flags of start, or --id ID)  an interactive conversation; a line with only . sends your answer
  poll     (--id ID | --all)                read the opener's new comments on the GitHub issues of conversations
  status   [--id ID]
  show     --id ID
  confirm  --id ID [--queue DIR] [--base BRANCH] [--as-opener-override]
  archive  --id ID --repo PATH [--trunk BRANCH]
  bench-version                             print the factory_config_version (FactoryBench cmd: subjects)
  bench-turn --state DIR                    one FactoryBench turn: JSON on stdin, one JSON reply on stdout

common flags: --omp-cmd CMD (omp) --omp-profile NAME (t12-worker) --omp-model M --omp-thinking LEVEL
              --max-cost USD (per session) --max-turns N (30) --builders K (2)
              --retry-tokens N (3) --recent-turns N (6) --github-api-base URL`

type repeated []string

func (r *repeated) String() string     { return strings.Join(*r, ",") }
func (r *repeated) Set(v string) error { *r = append(*r, v); return nil }

// usageError is a command line that is refused; it exits 2.
type usageError struct{ msg string }

func (e *usageError) Error() string { return e.msg }

// flags are the flags shared by the commands.
type flags struct {
	home, ompCmd, profile, model, thinking, maxCost, githubAPI *string
	maxTurns, builders, retryTokens, recentTurns               *int
}

func commonFlags(set *flag.FlagSet) flags {
	return flags{
		home:        set.String("home", "", "state home (scratch folder; conversations live in the database)"),
		ompCmd:      set.String("omp-cmd", "omp", "the omp command"),
		profile:     set.String("omp-profile", DefaultProfile, "omp profile the sessions run under"),
		model:       set.String("omp-model", "", "omp --model"),
		thinking:    set.String("omp-thinking", "", "omp --thinking"),
		maxCost:     set.String("max-cost", "", "USD one omp session may spend"),
		githubAPI:   set.String("github-api-base", "", "GitHub API base URL (default: the github-issues intake adapter's)"),
		maxTurns:    set.Int("max-turns", 0, "Context creator turns per conversation (30 on start)"),
		builders:    set.Int("builders", DefaultBuilders, "builder sessions in gate 4"),
		retryTokens: set.Int("retry-tokens", 0, "retries a conversation may spend on refused hand-overs and send-backs (3)"),
		recentTurns: set.Int("recent-turns", 0, "turns each turn's input shows in full (6)"),
	}
}

func (f flags) options() (Options, error) {
	cmd, err := drive.Split(*f.ompCmd)
	if err != nil || len(cmd) == 0 {
		return Options{}, &usageError{"argument --omp-cmd: not a command line: " + strconv.Quote(*f.ompCmd)}
	}
	o := Options{Home: *f.home, OmpCmd: cmd, Profile: *f.profile, Model: *f.model, Thinking: *f.thinking,
		MaxTurns: *f.maxTurns, Builders: *f.builders, RetryTokens: *f.retryTokens, RecentTurns: *f.recentTurns, GitHubAPI: *f.githubAPI}
	if o.Home == "" {
		return o, &usageError{"the following arguments are required: --home"}
	}
	if o.DB, err = schema.Open(context.Background()); err != nil {
		return o, err
	}
	if *f.maxCost != "" {
		cost, err := strconv.ParseFloat(*f.maxCost, 64)
		if err != nil || !(cost > 0) {
			return o, &usageError{"argument --max-cost: must be a number greater than 0: " + strconv.Quote(*f.maxCost)}
		}
		o.MaxCost = &cost
	}
	return o, nil
}

func parse(set *flag.FlagSet, args []string, required ...string) error {
	set.SetOutput(io.Discard)
	if err := set.Parse(args); err != nil {
		return &usageError{err.Error()}
	}
	if set.NArg() > 0 {
		return &usageError{"unrecognized arguments: " + strings.Join(set.Args(), " ")}
	}
	seen := map[string]bool{}
	set.Visit(func(f *flag.Flag) { seen[f.Name] = true })
	var missing []string
	for _, name := range required {
		if !seen[name] {
			missing = append(missing, "--"+name)
		}
	}
	if len(missing) > 0 {
		return &usageError{"the following arguments are required: " + strings.Join(missing, ", ")}
	}
	return nil
}

// Main runs one t12-cc command line and returns the exit status.
func Main(args []string, env Env) int {
	if env.Stdout == nil {
		env.Stdout = io.Discard
	}
	if env.Stderr == nil {
		env.Stderr = io.Discard
	}
	if len(args) == 0 {
		fmt.Fprintln(env.Stderr, usage)
		return 2
	}
	args = commandFirst(args)
	err := dispatch(args[0], args[1:], env)
	var u *usageError
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		fmt.Fprintln(env.Stdout, usage)
		return 0
	case errors.As(err, &u):
		fmt.Fprintf(env.Stderr, "%s\nt12-cc: error: %s\n", usage, u.msg)
		return 2
	}
	fmt.Fprintf(env.Stderr, "t12-cc: %v\n", err)
	return 1
}

// commands are the t12-cc commands.
var commands = []string{"start", "reply", "resume", "chat", "status", "show", "confirm", "archive", "poll", "bench-version", "bench-turn", "help"}

// boolFlags are the flags that take no value.
var boolFlags = map[string]bool{"as-opener-override": true, "all": true, "h": true, "help": true}

// commandFirst moves the command to the front when flags come before it: FactoryBench runs `<argv> bench-turn
// --state DIR` with a subject argv such as `t12-cc --omp-model m`, so the command is the last word of that
// command line and its flags may come before it.
func commandFirst(args []string) []string {
	if !strings.HasPrefix(args[0], "-") || args[0] == "-h" || args[0] == "--help" {
		return args
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			if name := strings.TrimLeft(a, "-"); !strings.Contains(name, "=") && !boolFlags[name] {
				i++
			}
			continue
		}
		if slices.Contains(commands, a) {
			rest := append(append([]string{}, args[:i]...), args[i+1:]...)
			return append([]string{a}, rest...)
		}
		return args
	}
	return args
}

func dispatch(cmd string, args []string, env Env) error {
	set := flag.NewFlagSet("t12-cc "+cmd, flag.ContinueOnError)
	f := commonFlags(set)
	engine := func() (*Engine, error) {
		o, err := f.options()
		if err != nil {
			return nil, err
		}
		return NewEngine(o, env), nil
	}
	switch cmd {
	case "-h", "--help", "help":
		return flag.ErrHelp
	case "bench-version":
		if err := parse(set, args); err != nil {
			return err
		}
		cfg, err := CurrentConfig(*f.model)
		if err != nil {
			return err
		}
		fmt.Fprintln(env.Stdout, cfg.Version)
		return nil
	case "bench-turn":
		state := set.String("state", "", "the folder that holds the whole conversation of this attempt")
		if err := parse(set, args, "state"); err != nil {
			return err
		}
		if *f.home == "" {
			*f.home = *state
		}
		o, err := f.options()
		if err != nil {
			return err
		}
		return BenchTurnMain(o, env, *state)
	case "start":
		a := startFlags(set)
		if err := parse(set, args, "home", "repo", "project"); err != nil {
			return err
		}
		sa, err := a.args()
		if err != nil {
			return err
		}
		e, err := engine()
		if err != nil {
			return err
		}
		_, err = e.Start(sa)
		return err
	case "reply":
		id := set.String("id", "", "conversation id")
		text := set.String("text", "", "the person's answer; without it, stdin")
		if err := parse(set, args, "home", "id"); err != nil {
			return err
		}
		e, err := engine()
		if err != nil {
			return err
		}
		answer := *text
		given := false
		set.Visit(func(f *flag.Flag) { given = given || f.Name == "text" })
		if !given {
			if answer, err = readAnswer(env.Stdin); err != nil {
				return err
			}
		}
		return e.Reply(*id, answer)
	case "resume":
		id := set.String("id", "", "conversation id")
		if err := parse(set, args, "home", "id"); err != nil {
			return err
		}
		e, err := engine()
		if err != nil {
			return err
		}
		return e.Resume(*id)
	case "chat":
		a := startFlags(set)
		id := set.String("id", "", "resume this conversation")
		if err := parse(set, args, "home"); err != nil {
			return err
		}
		e, err := engine()
		if err != nil {
			return err
		}
		if *id != "" {
			return e.Chat(*id, StartArgs{})
		}
		set.Visit(func(f *flag.Flag) {})
		sa, err := a.args()
		if err != nil {
			return err
		}
		if sa.Repo == "" || sa.Project == "" {
			return &usageError{"chat needs --id, or --repo and --project and a request"}
		}
		return e.Chat("", sa)
	case "poll":
		id := set.String("id", "", "poll this conversation")
		all := set.Bool("all", false, "poll every open conversation that started from a GitHub issue")
		if err := parse(set, args, "home"); err != nil {
			return err
		}
		if (*id == "") == !*all {
			return &usageError{"give --id ID or --all"}
		}
		e, err := engine()
		if err != nil {
			return err
		}
		return e.Poll(context.Background(), *id)
	case "status":
		id := set.String("id", "", "conversation id")
		if err := parse(set, args, "home"); err != nil {
			return err
		}
		e, err := engine()
		if err != nil {
			return err
		}
		return e.Status(*id)
	case "show":
		id := set.String("id", "", "conversation id")
		if err := parse(set, args, "home", "id"); err != nil {
			return err
		}
		e, err := engine()
		if err != nil {
			return err
		}
		return e.Show(*id)
	case "confirm":
		id := set.String("id", "", "conversation id")
		queue := set.String("queue", "", "folder for the task files (default <home>/queue)")
		base := set.String("base", "", "branch the change branch forks from (default the state home's trunk)")
		override := set.Bool("as-opener-override", false, "confirm although you are not the person who opened it")
		if err := parse(set, args, "home", "id"); err != nil {
			return err
		}
		e, err := engine()
		if err != nil {
			return err
		}
		return e.Confirm(*id, *queue, *base, *override)
	case "archive":
		id := set.String("id", "", "conversation id")
		repo := set.String("repo", "", "the project repository")
		trunk := set.String("trunk", "", "the branch the change was merged into (default: the conversation's trunk)")
		if err := parse(set, args, "home", "id", "repo"); err != nil {
			return err
		}
		e, err := engine()
		if err != nil {
			return err
		}
		return e.Archive(*id, *repo, *trunk)
	}
	return &usageError{"unknown command " + strconv.Quote(cmd)}
}

// start holds the flags that open a conversation.
type start struct {
	repo, project, request, requestFile, trunk, github *string
	files                                              *repeated
}

func startFlags(set *flag.FlagSet) start {
	s := start{
		repo:        set.String("repo", "", "the project repository"),
		project:     set.String("project", "", "the project's name in .t12/project.json"),
		request:     set.String("request", "", "what the person wants built"),
		requestFile: set.String("request-file", "", "a file with what the person wants built"),
		trunk:       set.String("trunk", "", "the branch whose profile and living specs apply (default: the state home's trunk, else main)"),
		github:      set.String("github", "", "start from a GitHub issue, owner/repo#N: its title and text are the request, its author the opener"),
		files:       &repeated{},
	}
	set.Var(s.files, "file", "a document to hand over (md, txt, json, csv, yaml, pdf, docx, xlsx); repeatable")
	return s
}

func (s start) args() (StartArgs, error) {
	a := StartArgs{Repo: *s.repo, Project: *s.project, Request: *s.request, Files: *s.files, Trunk: *s.trunk, GitHub: *s.github}
	if *s.requestFile != "" {
		if a.Request != "" {
			return a, &usageError{"give --request or --request-file, not both"}
		}
		b, err := os.ReadFile(*s.requestFile)
		if err != nil {
			return a, err
		}
		a.Request = string(b)
	}
	if a.Request == "" && a.GitHub == "" && (a.Repo != "" || a.Project != "") {
		return a, &usageError{"the request is missing: give --request TEXT, --request-file F or --github owner/repo#N"}
	}
	return a, nil
}

// readAnswer reads the person's answer from stdin; a terminal is not read (the answer is then empty, which
// runs the step that failed again).
func readAnswer(in io.Reader) (string, error) {
	if in == nil {
		return "", nil
	}
	if f, ok := in.(*os.File); ok {
		if info, err := f.Stat(); err == nil && info.Mode()&os.ModeCharDevice != 0 {
			return "", nil
		}
	}
	b, err := io.ReadAll(in)
	return string(b), err
}

// Chat is an interactive conversation on the terminal: each Context creator message is printed, and the
// person's answer is read until a line with only a dot. End of input leaves the conversation resumable with
// `chat --id`. With id "" it starts one from a; otherwise it resumes id.
func (e *Engine) Chat(id string, a StartArgs) error {
	e.hints = false
	if err := e.checkOptions(); err != nil {
		return err
	}
	if id == "" {
		var err error
		if id, err = e.Start(a); err != nil {
			return err
		}
	} else if err := e.resume(id); err != nil {
		return err
	}
	in := bufio.NewReader(e.Stdin)
	for {
		st, err := e.store.Load(id)
		if err != nil {
			return err
		}
		if st.Status != StatusDrafting {
			e.printf("\nThe conversation is %s.\n", st.Status)
			return nil
		}
		if st.PausedFor != PausedPerson {
			return fmt.Errorf("conversation %s: a step did not finish; run `t12-cc chat --home %s --id %s` again", id, e.Home, id)
		}
		e.printf("\nYour answer (end with a line containing only a dot; Ctrl-D leaves the conversation for later):\n")
		var lines []string
		eof := false
		for {
			line, err := in.ReadString('\n')
			trimmed := strings.TrimRight(line, "\r\n")
			if strings.TrimSpace(trimmed) == "." {
				break
			}
			if line != "" {
				lines = append(lines, trimmed)
			}
			if err != nil {
				eof = true
				break
			}
		}
		text := strings.TrimSpace(strings.Join(lines, "\n"))
		if eof && text == "" {
			e.printf("\nThe conversation is saved. Continue with: t12-cc chat --home %s --id %s\n", e.Home, id)
			return nil
		}
		if text == "" {
			continue
		}
		if err := e.Reply(id, text); err != nil {
			return err
		}
		if eof {
			e.printf("\nThe conversation is saved. Continue with: t12-cc chat --home %s --id %s\n", e.Home, id)
			return nil
		}
	}
}

// resume shows where a conversation stands, and runs the step it waits for when that is not the person's turn.
func (e *Engine) resume(id string) error {
	st, err := e.store.Load(id)
	if err != nil {
		return err
	}
	switch {
	case st.Status == StatusReady:
		e.summary(st)
		e.printf("Only %s can confirm: t12-cc confirm --home %s --id %s\n", st.Opener, e.Home, id)
	case st.Status != StatusDrafting:
		e.summary(st)
	case st.PausedFor == PausedPerson:
		if st.Pending != nil {
			e.sayContact(st.Pending, st.ID, st.MaxTurns, st.Cost())
			break
		}
		turns, err := e.store.Transcript(id)
		if err != nil {
			return err
		}
		for _, turn := range slices.Backward(turns) {
			if turn.Speaker == SpeakerCreator && !turn.Withheld {
				e.sayContact(&Contact{Move: turn.Move, Turn: turn.N, Message: turn.Message}, st.ID, st.MaxTurns, st.Cost())
				break
			}
		}
	default:
		return e.Reply(id, "")
	}
	return nil
}

// printResult prints what a step has for the person: the factory's notes and the Context creator's messages, in
// order.
func (e *Engine) printResult(res *Result) {
	for _, o := range res.Outputs {
		switch {
		case o.Contact != nil && o.Handover:
			e.printf("\n%s\n", o.Contact.Message)
		case o.Contact != nil:
			e.sayContact(o.Contact, res.ID, res.MaxTurns, res.Cost)
		default:
			e.printf("%s", o.Note)
		}
	}
}

// sayContact prints a Context creator message to the person at the terminal: the message, the recommended answer
// and the numbered options, then where the conversation stands.
func (e *Engine) sayContact(c *Contact, id string, maxTurns int, cost float64) {
	e.printf("\n%s\n\n[turn %d of %d, %s; %s so far]\n", ContactText(*c, true), c.Turn, maxTurns, c.Move, dollars(cost))
	if e.hints {
		e.printf("answer with: t12-cc reply --home %s --id %s --text \"...\"\n", e.Home, id)
	}
}
