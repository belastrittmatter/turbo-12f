package credhome

import (
	"os"
	"strings"
)

const Env = "T12_CREDENTIALS_HOME"

func Dir() string {
	if d := strings.TrimSpace(os.Getenv(Env)); d != "" {
		return d
	}
	if h := strings.TrimSpace(os.Getenv("HOME")); h != "" {
		return h
	}
	h, _ := os.UserHomeDir()
	return h
}
