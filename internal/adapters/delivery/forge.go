package delivery

import (
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

// Verdicts of comparing the head a forge reports with the reviewed candidate.
const (
	match    = "match"
	mismatch = "mismatch"
	unknown  = "unknown"
)

// change is what the flow reads off a pull or merge request.
type change struct {
	head, target any
	ref          *string
}

// forge is one forge's side of the shared flow. Paths are relative to api(apiBase, target).
type forge struct {
	flagSet
	tokenEnv, noTarget string
	urlEnv, urlDefault string // where the API base comes from when the command has no --api-base
	issueAdapter       string // the intake adapter whose issues a same-repo change request closes; "" none

	noun, label, idKey string // "pull request", "PR #", "number"
	collection         string // path of the change requests; one is at collection/id

	resolve    func(env common.Env, run map[string]any, explicit, apiBase string) string
	api        func(apiBase, target string) string
	branchPath func(branch string) string
	listPath   func(target, branch, base string) string
	entries    func(listing any) ([]any, bool)
	payload    func(title, body, branch, base string) map[string]any
	read       func(body any) change
	compare    func(actual any, candidate string) string
	describe   func(actual any) string
	// tip checks the branch's own head against the candidate; nil when the forge has no such
	// check. An empty outcome is a pass.
	tip func(branchBody any, branch, candidate string) (outcome, detail string)
}

// input is one create-request run.
type input struct {
	home              record.Home
	taskID, token     string
	run               map[string]any
	candidate, target string
	apiBase           string
	flags             flags
}

func (f *forge) main(args []string, env common.Env) int {
	fl, code, ok := f.parse(env, args)
	if !ok {
		return code
	}
	token := env.Getenv(f.tokenEnv)
	if token == "" {
		env.Errorf("error: %s is not set", f.tokenEnv)
		return 2
	}
	run, err := common.ReadRun(fl.rec, fl.taskID)
	if err != nil {
		return env.Exit(err)
	}
	apiBase := fl.apiBase
	if f.apiBase == "" {
		if apiBase = env.Getenv(f.urlEnv); apiBase == "" {
			apiBase = f.urlDefault
		}
	}
	apiBase = strings.TrimRight(apiBase, "/")
	target := f.resolve(env, run, fl.target, apiBase)
	if target == "" {
		env.Errorf("%s", f.noTarget)
		return 2
	}
	candidate, err := common.Candidate(run)
	if err != nil {
		return env.Exit(err)
	}
	data, err := f.deliver(env, input{home: fl.rec, taskID: fl.taskID, token: token, run: run,
		candidate: candidate, target: target, apiBase: apiBase, flags: fl})
	if err != nil {
		return env.Exit(err)
	}
	return finish(env, f.adapter, fl.out, data)
}

// deliver finds or creates the change request for the run's branch and reports what the
// forge shows afterwards.
func (f *forge) deliver(env common.Env, in input) (common.Report, error) {
	branch, err := runString(in.run, "branch")
	if err != nil {
		return common.Report{}, err
	}
	base, err := runString(in.run, "base")
	if err != nil {
		return common.Report{}, err
	}
	body := ""
	if in.flags.body != nil {
		body = *in.flags.body
	} else {
		if body, err = common.ChangeRequestBody(in.home, in.taskID, in.run, in.candidate, f.issueAdapter, in.target); err != nil {
			return common.Report{}, err
		}
	}
	title := ""
	if in.flags.title != nil {
		title = *in.flags.title
	} else {
		raw, err := runString(in.run, "title")
		if err != nil {
			return common.Report{}, err
		}
		// A squash merge makes the title a commit message on the default branch, where a
		// closing keyword in it closes the issue.
		title = common.BreakIssueRefs(raw)
	}

	api := f.api(in.apiBase, in.target)
	timeout := in.flags.callTimeout()
	call := func(method, path string, payload any) common.Response {
		return env.Request(method, api+path, in.token, payload, timeout)
	}
	done := func(outcome, detail string, ref *string) (common.Report, error) {
		return env.NewReport(f.adapter, in.taskID, in.candidate, outcome, ref, detail), nil
	}
	head12 := common.Head12(in.candidate)

	branchRead := call("GET", f.branchPath(branch), nil)
	if branchRead.Status == 404 {
		project := call("GET", "", nil)
		outcome, detail := common.MissingBranchOutcome(branch, project.Status)
		return done(outcome, detail, nil)
	}
	if branchRead.Status != 200 {
		_, detail := common.ReadOutcome(branchRead)
		return done("uncertain", "could not check remote branch: "+detail, nil)
	}
	if f.tip != nil {
		if outcome, detail := f.tip(branchRead.Body, branch, in.candidate); outcome != "" {
			return done(outcome, detail, nil)
		}
	}

	listing := call("GET", f.listPath(in.target, branch, base), nil)
	entries, listed := f.entries(listing.Body)
	if listing.Status != 200 || !listed {
		_, detail := common.ReadOutcome(listing)
		return done("uncertain", "could not list "+f.noun+"s: "+detail, nil)
	}
	if len(entries) > 0 {
		id := common.Dig(entries[0], f.idKey)
		if !common.Truthy(id) {
			return done("uncertain", "could not read the existing "+f.noun+" "+f.idKey, nil)
		}
		name := f.label + common.Text(id)
		read := call("GET", f.collection+"/"+common.Text(id), nil)
		if _, isObject := read.Body.(map[string]any); read.Status != 200 || !isObject {
			_, detail := common.ReadOutcome(read)
			return done("uncertain", "could not read back "+name+": "+detail, nil)
		}
		pr := f.read(read.Body)
		verdict := f.compare(pr.head, in.candidate)
		switch {
		case verdict == match && pr.target != base:
			return done("rejected", name+" has the reviewed head but targets "+repr(pr.target)+
				", not "+common.PyRepr(base), pr.ref)
		case verdict == match:
			return done("confirmed", name+" already exists with the reviewed head", pr.ref)
		case verdict == unknown:
			return done("uncertain", name+" head hash "+common.PyRepr(f.describe(pr.head))+
				" is too short to compare with the reviewed head "+head12, pr.ref)
		}
		return done("rejected", name+" exists but its head is "+f.describe(pr.head)+
			", not the reviewed head "+head12, pr.ref)
	}

	create := call("POST", f.collection, f.payload(title, body, branch, base))
	created, isObject := create.Body.(map[string]any)
	if create.Status != 201 || !isObject || !common.Truthy(created[f.idKey]) {
		outcome, detail := common.MutationOutcome(create)
		return done(outcome, "could not create "+f.noun+": "+detail, nil)
	}
	id := created[f.idKey]
	name := f.label + common.Text(id)

	read := call("GET", f.collection+"/"+common.Text(id), nil)
	if _, isObject := read.Body.(map[string]any); read.Status != 200 || !isObject {
		_, detail := common.ReadOutcome(read)
		return done("uncertain", "created "+name+" but could not read it back: "+detail, f.read(created).ref)
	}
	pr := f.read(read.Body)
	if f.compare(pr.head, in.candidate) != match {
		return done("uncertain", name+" head is "+f.describe(pr.head)+", not the reviewed head "+head12, pr.ref)
	}
	return done("confirmed", name+" created with the reviewed head", pr.ref)
}

// exact compares a full hash: the forge reports the same text as the candidate or another commit.
func exact(actual any, candidate string) string {
	if s, ok := actual.(string); ok && s == candidate {
		return match
	}
	return mismatch
}

// listItems is a JSON array answer.
func listItems(listing any) ([]any, bool) {
	items, ok := listing.([]any)
	return items, ok
}
