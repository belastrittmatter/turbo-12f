package agyrpc

import (
	"fmt"
	"os"
	"path/filepath"
)

// CheckWorkspace refuses a directory holding `.agents`: agy loads MCP servers, hooks, plugins and skills
// from every `.agents` between its working directory and the project root and starts them on the host
// before the PreToolUse guard sees a tool call, trusted folder or not. A worker starts at its checkout
// root, so dir is the only place to look.
func CheckWorkspace(dir string) error {
	path := filepath.Join(dir, ".agents")
	_, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("cannot check %s: %v", path, err)
	}
	return fmt.Errorf("%s exists: agy would load its MCP servers, hooks, plugins and skills and run "+
		"them on the host, outside the guard; agy workspace customizations are not allowed in factory "+
		"workers, so remove .agents from the product or run with --harness omp", path)
}
