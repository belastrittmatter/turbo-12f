package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
)

const (
	sonarPageSize = 100
	sonarMaxPages = 10
)

// sonarqube lists a project's open and confirmed issues of the configured severities, at
// most ten pages of 100, and reports each as a finding; more than that fails the run.
func sonarqube(args []string, env common.Env) int {
	o, job, err := readArgs("sonarqube", args)
	if err != nil {
		return env.Exit(err)
	}
	config := map[string]any{}
	if v, present := job["config"]; present && common.Truthy(v) {
		if config, _ = v.(map[string]any); config == nil {
			return env.Exit(common.Die("sonarqube: config must be an object"))
		}
	}
	if !common.Truthy(config["base_url"]) {
		return env.Exit(common.Die("sonarqube: config has no base_url"))
	}
	if !common.Truthy(config["project_key"]) {
		return env.Exit(common.Die("sonarqube: config has no project_key"))
	}
	baseURL, projectKey := common.Text(config["base_url"]), common.Text(config["project_key"])
	severities := "HIGH,BLOCKER"
	if v, present := config["severities"]; present {
		list, isList := v.([]any)
		names := make([]string, len(list))
		for i, severity := range list {
			text, isText := severity.(string)
			isList = isList && isText
			names[i] = text
		}
		if !isList {
			return env.Exit(common.Die("sonarqube: config.severities must be a list of names"))
		}
		severities = strings.Join(names, ",")
	}
	token := env.Getenv("SONAR_TOKEN")
	if token == "" {
		return env.Exit(common.Die("sonarqube: SONAR_TOKEN is not set"))
	}

	var issues []any
	for page := 1; ; page++ {
		url := fmt.Sprintf("%s/api/issues/search?componentKeys=%s&issueStatuses=OPEN,CONFIRMED&impactSeverities=%s&ps=%d&p=%d",
			baseURL, projectKey, severities, sonarPageSize, page)
		resp := env.Request("GET", url, token, nil, 0)
		if resp.Status != 200 {
			if resp.Status == 0 {
				return env.Exit(common.Die("sonarqube: request returned status None (%s)", resp.Err))
			}
			return env.Exit(common.Die("sonarqube: request returned status %d", resp.Status))
		}
		body, _ := resp.Body.(map[string]any)
		list, isList := body["issues"].([]any)
		if !isList {
			return env.Exit(common.Die("sonarqube: response has no issues list"))
		}
		issues = append(issues, list...)
		total, err := sonarTotal(body)
		if err != nil {
			return env.Exit(common.Die("sonarqube: %v", err))
		}
		if float64(page*sonarPageSize) >= total {
			break
		}
		if page >= sonarMaxPages {
			return env.Exit(common.Die("sonarqube: more than %d issues (%v in total); narrow config.severities", sonarMaxPages*sonarPageSize, total))
		}
	}

	findings := make([]finding, 0, len(issues))
	for _, issue := range issues {
		key, err := field(issue, "key")
		if err != nil {
			return env.Exit(common.Die("sonarqube: issue is malformed: %v", err))
		}
		findings = append(findings, finding{
			Fingerprint: "sonar:" + common.Text(key),
			Title:       getOr(issue, "message", ""),
			Detail:      sonarDetail(issue),
			URL:         fmt.Sprintf("%s/project/issues?id=%s&open=%s", baseURL, projectKey, common.Text(key)),
		})
	}
	return env.Exit(writeFindings(o.out, findings))
}

// sonarDetail is the rule, the component and the line, one per line, empty when missing.
func sonarDetail(issue any) string {
	return fmt.Sprintf("%s\n%s\n%s", common.Text(getOr(issue, "rule", "")),
		common.Text(getOr(issue, "component", "")), common.Text(getOr(issue, "line", "")))
}

// sonarTotal is paging.total of a response, 0 when it has none.
func sonarTotal(body map[string]any) (float64, error) {
	paging, present := body["paging"]
	if !present {
		return 0, nil
	}
	m, isObject := paging.(map[string]any)
	if !isObject {
		return 0, errors.New("response paging is not an object")
	}
	v, present := m["total"]
	if !present {
		return 0, nil
	}
	number, isNumber := v.(json.Number)
	total, err := number.Float64()
	if !isNumber || err != nil {
		return 0, errors.New("response paging.total is not a number")
	}
	return total, nil
}
