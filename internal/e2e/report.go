package e2e

import (
	"encoding/json"
	"strings"
)

type Result struct {
	Title, File, Message string
	OK                   bool
}

type suite struct {
	File   string  `json:"file"`
	Suites []suite `json:"suites"`
	Specs  []struct {
		Title string `json:"title"`
		OK    bool   `json:"ok"`
		Tests []struct {
			Results []struct {
				Error struct {
					Message string `json:"message"`
				} `json:"error"`
			} `json:"results"`
		} `json:"tests"`
	} `json:"specs"`
}

func ParseReport(data []byte) ([]Result, error) {
	var rep struct {
		Suites []suite `json:"suites"`
	}
	if err := json.Unmarshal(data, &rep); err != nil {
		return nil, err
	}
	var out []Result
	var walk func([]suite, string)
	walk = func(suites []suite, parent string) {
		for _, s := range suites {
			file := parent
			if s.File != "" {
				file = s.File
			}
			for _, sp := range s.Specs {
				r := Result{Title: sp.Title, File: file, OK: sp.OK}
				for _, t := range sp.Tests {
					for _, res := range t.Results {
						if res.Error.Message != "" {
							r.Message = res.Error.Message
						}
					}
				}
				out = append(out, r)
			}
			walk(s.Suites, file)
		}
	}
	walk(rep.Suites, "")
	return out, nil
}

func (r Result) IsScenario(id string) bool {
	return r.Title == id || strings.HasPrefix(r.Title, id+" ")
}

func ScenarioID(path string) string {
	if !strings.HasPrefix(path, Dir+"/") || !strings.HasSuffix(path, ".feature") {
		return ""
	}
	base := path[strings.LastIndex(path, "/")+1:]
	return strings.TrimSuffix(base, ".feature")
}
