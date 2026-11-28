package record

import (
	"os"
	"path/filepath"
	"strings"
)

const HomeEnv = "T12_HOME"

var ReservedProductNames = map[string]bool{
	"home":     true,
	"cache":    true,
	"tmp":      true,
	"src":      true,
	"releases": true,
	"current":  true,
}

func ResolveHome(raw string) (string, error) {
	v := strings.TrimSpace(raw)
	if v == "" {
		v = strings.TrimSpace(os.Getenv(HomeEnv))
	}
	if v == "" || v == "~" || strings.HasPrefix(v, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		if v == "" {
			v = filepath.Join(home, "t12", "home")
		} else if v == "~" {
			v = home
		} else {
			v = filepath.Join(home, strings.TrimPrefix(v, "~/"))
		}
	}
	return filepath.Abs(v)
}

func DefaultHome() (string, error) {
	return ResolveHome("")
}

func DefaultRoot() (string, error) {
	h, err := DefaultHome()
	if err != nil {
		return "", err
	}
	return filepath.Dir(h), nil
}

func ProductDir(homeDir, slug string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(homeDir)), slug)
}
