package agyrpc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// AuthLabel names agy with the way its run signs in, for the progress lines and errors a person reads: an API key
// and a Google sign-in fail in different ways, and the person must see which one this run used. env is the
// session's environment and home its scratch home.
func AuthLabel(env []string, home string) string {
	for _, kv := range env {
		switch k, v, _ := strings.Cut(kv, "="); k {
		case "GEMINI_API_KEY":
			if v != "" {
				return "agy (Gemini API key)"
			}
		case "AGY_ADC_AUTH":
			if v == "1" || strings.EqualFold(v, "true") {
				return "agy (Google application default credentials)"
			}
		}
	}
	cli := filepath.Join(home, ".gemini", "antigravity-cli")
	if _, err := os.Stat(filepath.Join(cli, "antigravity-oauth-token")); err == nil {
		if p := settingsGCPProject(filepath.Join(cli, "settings.json")); p != "" {
			return "agy (Google Cloud project " + p + ")"
		}
		return "agy (Google sign-in)"
	}
	return "agy"
}

// settingsGCPProject is the Google Cloud project a session's settings.json names for its Google sign-in (gcp.project),
// "" when it names none.
func settingsGCPProject(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cfg struct {
		GCP struct {
			Project string `json:"project"`
		} `json:"gcp"`
	}
	if json.Unmarshal(raw, &cfg) != nil {
		return ""
	}
	return strings.TrimSpace(cfg.GCP.Project)
}
