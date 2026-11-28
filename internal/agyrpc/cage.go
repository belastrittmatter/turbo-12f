package agyrpc

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
)

func CageSession(exec []string, worktree, stateHome string) (map[string]string, string, error) {
	if len(exec) == 0 {
		return nil, "", fmt.Errorf("agy: no lane cage; agent commands never run uncaged")
	}
	if err := CheckWorkspace(worktree); err != nil {
		return nil, "", err
	}
	common, err := gitio.Run(worktree, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, "", fmt.Errorf("agy: git common dir of %s: %w", worktree, err)
	}
	prefix, err := json.Marshal(exec)
	if err != nil {
		return nil, "", err
	}
	deny := []string{filepath.Join(worktree, ".git"), common, filepath.Join(worktree, ".agents"), filepath.Join(stateHome, "requests")}
	for _, d := range deny {
		if rel, err := filepath.Rel(d, worktree); err == nil && (rel == "." || !strings.HasPrefix(rel, "..")) {
			return nil, "", fmt.Errorf("agy: the write denial %s would cover the worktree %s", d, worktree)
		}
	}
	return map[string]string{"T12_CAGE_EXEC": string(prefix)}, Settings(exec, deny), nil
}
