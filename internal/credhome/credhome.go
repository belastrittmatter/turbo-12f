// Package credhome names the folder a run's harnesses read sign-in files from. It is separate from package
// connections so the core and the roles can find that folder without linking the connections' network code.
package credhome

import (
	"os"
	"strings"
)

// Env names the environment variable a run process reads its credential files from instead of the host's home
// directory: the agy and omp sign-in files of the person the run is for. See Dir.
const Env = "T12_CREDENTIALS_HOME"

// Dir is the directory the harnesses look for sign-in files in: the run's credential home when there is one,
// else the process's home directory. Code that used to read $HOME for credentials calls this.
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
