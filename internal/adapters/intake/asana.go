package intake

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

const (
	asanaPage   = 20
	asanaFields = "name,notes,html_notes,completed,permalink_url,tags.name"
)

// description is the task's text as markdown: its rich text converted, or its plain notes
// when it has none.
func description(task map[string]any) string {
	if html, _ := task["html_notes"].(string); html != "" {
		return HTMLToMarkdown(html)
	}
	return common.Str(task["notes"])
}

// asanaList is every task of a paged Asana list. Asana pages by offset, so the listing
// ends when a page names no next offset.
func asanaList(env common.Env, listURL, token string) ([]map[string]any, error) {
	var items []map[string]any
	offset := ""
	for range maxPages * 10 {
		pairs := []string{"opt_fields", asanaFields, "limit", strconv.Itoa(asanaPage)}
		if offset != "" {
			pairs = append(pairs, "offset", offset)
		}
		resp := env.Request("GET", listURL+"?"+query(pairs...), token, nil, 0)
		body, _ := resp.Body.(map[string]any)
		data, isList := body["data"].([]any)
		if resp.Status != 200 || !isList {
			_, detail := common.ReadOutcome(resp)
			return nil, fmt.Errorf("could not list Asana tasks: %s", detail)
		}
		for _, raw := range data {
			if task, ok := raw.(map[string]any); ok {
				items = append(items, task)
			}
		}
		offset = ""
		if next := common.Dig(body, "next_page", "offset"); common.Truthy(next) {
			offset = common.Text(next)
		}
		if offset == "" {
			return items, nil
		}
	}
	return nil, errors.New("the Asana listing never ended")
}

// listAsana is the open tasks of a project that carry the tag, and their approved open
// sub-tasks. A task with open sub-tasks is a parent, and intake refuses it; its sub-tasks
// run on their own.
func listAsana(env common.Env, apiBase, project, tag, token string) ([]issue, error) {
	base := strings.TrimRight(apiBase, "/")
	var issues []issue
	var collect func(tasks []map[string]any) error
	collect = func(tasks []map[string]any) error {
		type approved struct {
			gid  int
			task map[string]any
		}
		var found []approved
		for _, task := range tasks {
			if common.Truthy(task["completed"]) || !hasTag(task["tags"], tag) {
				continue
			}
			gid, ok := intOf(task["gid"])
			if !ok {
				return fmt.Errorf("a task has no usable gid: %s", common.Text(task["gid"]))
			}
			found = append(found, approved{gid, task})
		}
		slices.SortStableFunc(found, func(a, b approved) int { return cmp.Compare(a.gid, b.gid) })
		for _, a := range found {
			children, err := asanaList(env, fmt.Sprintf("%s/tasks/%s/subtasks", base, common.Text(a.task["gid"])), token)
			if err != nil {
				return err
			}
			open := 0
			for _, c := range children {
				if !common.Truthy(c["completed"]) {
					open++
				}
			}
			issues = append(issues, issue{Number: a.gid, Title: titleText(a.task["name"]), Body: description(a.task),
				URL: common.Str(a.task["permalink_url"]), SubIssues: open, Tags: tagNames(a.task["tags"])})
			if err := collect(children); err != nil {
				return err
			}
		}
		return nil
	}
	tasks, err := asanaList(env, fmt.Sprintf("%s/projects/%s/tasks", base, project), token)
	if err == nil {
		err = collect(tasks)
	}
	return issues, err
}

func hasTag(tags any, tag string) bool {
	list, _ := tags.([]any)
	for _, t := range list {
		if name, ok := t.(map[string]any); ok && strings.ToLower(common.Str(name["name"])) == strings.ToLower(tag) {
			return true
		}
	}
	return false
}

// tagNames are the names of a task's tags.
func tagNames(tags any) []string {
	var names []string
	list, _ := tags.([]any)
	for _, t := range list {
		if tag, ok := t.(map[string]any); ok {
			if name := strings.TrimSpace(common.Str(tag["name"])); name != "" {
				names = append(names, name)
			}
		}
	}
	return names
}

const projectTagPrefix = "project:"

// legacyProjectTagPrefix is the tag the Asana tasks of a workspace carried before the project rename. Those
// tags live in Asana, not in the factory's state, so they stay accepted.
const legacyProjectTagPrefix = "product:"

// projectFromTags is the project an Asana task belongs to: the name in its one
// `project:<name>` tag (matched without regard to case, as Asana's own tag filter is),
// which must be one of the projects the profile declares. Otherwise reason says why the
// task is skipped.
func projectFromTags(tags, declared []string) (project, reason string) {
	var named []string
	for _, t := range tags {
		lower := strings.ToLower(t)
		switch {
		case strings.HasPrefix(lower, projectTagPrefix):
			named = append(named, strings.TrimSpace(strings.TrimPrefix(lower, projectTagPrefix)))
		case strings.HasPrefix(lower, legacyProjectTagPrefix):
			named = append(named, strings.TrimSpace(strings.TrimPrefix(lower, legacyProjectTagPrefix)))
		}
	}
	list := strings.Join(declared, ", ")
	switch {
	case len(named) == 0:
		return "", fmt.Sprintf("the task has no %s<name> tag; the profile declares the projects %s", projectTagPrefix, list)
	case len(named) > 1:
		return "", fmt.Sprintf("the task has %d project tags (%s); it needs exactly one", len(named), strings.Join(named, ", "))
	case !slices.Contains(declared, named[0]):
		return "", fmt.Sprintf("the tag %s%s names no project the profile declares (%s)", projectTagPrefix, named[0], list)
	}
	return named[0], ""
}
