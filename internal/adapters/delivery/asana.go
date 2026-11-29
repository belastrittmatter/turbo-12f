package delivery

import (
	"net/url"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

var asanaFlags = flagSet{adapter: "asana", command: "complete", targetFlag: "task",
	targetHelp: "Asana task GID (default: task file asana_task_gid)",
	apiBase:    "https://app.asana.com/api/1.0"}

// asanaMain marks the Asana task complete with a comment that carries the manifest summary
// and the reviewed head, then reads the task back.
func asanaMain(args []string, env common.Env) int {
	fl, code, ok := asanaFlags.parse(env, args)
	if !ok {
		return code
	}
	token := env.Getenv("ASANA_TOKEN")
	if token == "" {
		env.Errorf("error: ASANA_TOKEN is not set")
		return 2
	}
	run, err := common.ReadRun(fl.rec, fl.taskID)
	if err != nil {
		return env.Exit(err)
	}
	gid := fl.target
	if gid == "" {
		gid = text(run["asana_task_gid"])
	}
	if source, _ := run["source"].(map[string]any); gid == "" && common.Str(source["adapter"]) == "asana-tasks" {
		ref := text(source["ref"])
		gid = ref[strings.LastIndex(ref, "#")+1:]
	}
	if gid == "" {
		env.Errorf("error: cannot determine the Asana task; pass --task or set asana_task_gid in the task")
		return 2
	}
	candidate, err := common.Candidate(run)
	if err != nil {
		return env.Exit(err)
	}
	manifest, err := common.ManifestText(fl.rec, fl.taskID)
	if err != nil {
		return env.Exit(err)
	}
	data := complete(env, fl, run, candidate, manifest, gid, strings.TrimRight(fl.apiBase, "/"), token)
	return finish(env, "asana", fl.out, data)
}

func complete(env common.Env, fl flags, run map[string]any, candidate, manifest, gid, apiBase, token string) common.Report {
	timeout := fl.callTimeout()
	taskURL := apiBase + "/tasks/" + url.PathEscape(gid)
	done := func(outcome, detail string, ref *string) common.Report {
		return env.NewReport("asana", fl.taskID, candidate, outcome, ref, detail)
	}
	// readTask is the task as Asana shows it; a nil task comes with the outcome to report.
	readTask := func() (data map[string]any, outcome, detail string) {
		r := env.Request("GET", taskURL+"?opt_fields=completed,name,permalink_url", token, nil, timeout)
		if r.Status == 404 {
			return nil, "rejected", "Asana task " + gid + " not found"
		}
		body, isObject := r.Body.(map[string]any)
		if r.Status != 200 || !isObject {
			outcome, detail := common.ReadOutcome(r)
			return nil, outcome, "could not read Asana task: " + detail
		}
		data, _ = body["data"].(map[string]any)
		if data == nil {
			data = map[string]any{}
		}
		return data, "", ""
	}

	current, outcome, detail := readTask()
	if current == nil {
		return done(outcome, detail, nil)
	}
	if common.Truthy(current["completed"]) {
		return done("confirmed", "Asana task "+gid+" is already complete", common.Ref(current["permalink_url"]))
	}

	var criteria []string
	if list, ok := run["acceptance_criteria"].([]any); ok {
		for _, c := range list {
			criteria = append(criteria, common.Text(c))
		}
	}
	comment := "Delivered by turbo-12f: " + common.Text(run["title"]) + "\n" +
		"Candidate: " + candidate + "\n" +
		"Acceptance criteria: " + strings.Join(criteria, "; ") + "\n"
	if manifest != "" {
		comment += "\n" + manifest
	}
	r := env.Request("POST", taskURL+"/stories", token,
		map[string]any{"data": map[string]any{"text": comment}}, timeout)
	if r.Status != 201 {
		outcome, detail := common.MutationOutcome(r)
		return done(outcome, "could not comment on Asana task: "+detail, nil)
	}
	r = env.Request("PUT", taskURL, token,
		map[string]any{"data": map[string]any{"completed": true}}, timeout)
	if r.Status != 200 {
		outcome, detail := common.MutationOutcome(r)
		return done(outcome, "could not complete Asana task: "+detail, nil)
	}

	current, outcome, detail = readTask()
	if current == nil {
		return done(outcome, detail, nil)
	}
	if !common.Truthy(current["completed"]) {
		return done("uncertain", "Asana task "+gid+" still shows incomplete after completing it",
			common.Ref(current["permalink_url"]))
	}
	return done("confirmed", "Asana task "+gid+" completed", common.Ref(current["permalink_url"]))
}
