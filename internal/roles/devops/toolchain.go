package devops

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/product"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
)

var systemBinDirs = []string{"/bin", "/sbin", "/usr/bin", "/usr/sbin", "/usr/local/bin", "/usr/local/sbin"}

func SuggestToolchainDirs() ([]string, error) {
	var dirs []string
	for _, tool := range []string{"node", "npm"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			return nil, fmt.Errorf("%s is not on PATH", tool)
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, err
		}
		bin := filepath.Dir(real)
		if slices.Contains(systemBinDirs, bin) {
			continue
		}
		root := bin
		if filepath.Base(bin) == "bin" {
			root = filepath.Dir(bin)
		}
		if !slices.Contains(dirs, root) {
			dirs = append(dirs, root)
		}
	}
	home, _ := os.UserHomeDir()
	if _, err := sandbox.ToolchainDirs(func(string) string { return strings.Join(dirs, string(os.PathListSeparator)) }, home); err != nil {
		return nil, err
	}
	return dirs, nil
}

func UseHostToolchain() (string, error) {
	if !sandbox.LandlockAvailable() {
		return "", nil
	}
	if v := os.Getenv("T12_TOOLCHAIN_DIRS"); v != "" {
		return v, nil
	}
	dirs, err := SuggestToolchainDirs()
	if err != nil {
		return "", err
	}
	v := strings.Join(dirs, string(os.PathListSeparator))
	if v == "" {
		return "", nil
	}
	return v, os.Setenv("T12_TOOLCHAIN_DIRS", v)
}

type Toolchain struct {
	Node      string `json:"node,omitempty"`
	NPM       string `json:"npm,omitempty"`
	Runtime   string `json:"runtime,omitempty"`
	Git       string `json:"git"`
	CagedNode string `json:"caged_node,omitempty"`
}

func (t Toolchain) String() string {
	switch {
	case t.Node != "":
		return fmt.Sprintf("node %s, npm %s, git %s", t.Node, t.NPM, t.Git)
	case t.Runtime != "":
		return fmt.Sprintf("%s, git %s", t.Runtime, t.Git)
	default:
		return fmt.Sprintf("git %s", t.Git)
	}
}

func runtimeKind(prod product.Product) string {
	cmds := [][]string{
		prod.Commands.Install,
		prod.Commands.Build,
		prod.Commands.Lint,
		prod.Commands.Typecheck,
		prod.Commands.Unit,
		prod.Commands.DeployDryRun,
	}
	sawCommand := false
	for _, argv := range cmds {
		if len(argv) == 0 {
			continue
		}
		bin := filepath.Base(argv[0])
		switch bin {
		case "go":
			return "go"
		case "python3", "python", "pytest":
			return "python"
		case "cargo", "rustc":
			return "rust"
		case "bun", "bunx":
			return "bun"
		case "node", "npm", "npx", "yarn", "pnpm":
			return "node"
		case "true", "false":
		default:
			sawCommand = true
		}
	}
	if !sawCommand {
		return "generic"
	}
	return "node"
}

func (s *session) probeRuntime(dir string, argv []string) (string, string, error) {
	tool := argv[0]
	hostVer := ""
	if s.adapter != "docker" {
		r, err := s.host("probe-"+tool, dir, argv)
		if err != nil {
			return "", "", err
		}
		if !r.ok() {
			return "", fmt.Sprintf("%s is not usable on the host: %s", tool, r.failure()), nil
		}
		hostVer = strings.TrimSpace(r.Obs.Stdout)
	}
	r, err := s.caged("probe-caged-"+tool, dir, argv)
	if err != nil {
		return "", "", err
	}
	if !r.ok() {
		if s.adapter == "docker" {
			return "", fmt.Sprintf("%s does not run in the docker image %s (%s); set cage_image in %s to an image with %s",
				tool, s.image, r.failure(), product.ProductPath, tool), nil
		}
		return "", fmt.Sprintf("%s does not run inside the %s cage (%s)", tool, r.Obs.Sandbox, r.failure()), nil
	}
	cagedVer := strings.TrimSpace(r.Obs.Stdout)
	if hostVer != "" && cagedVer != hostVer {
		return "", fmt.Sprintf("%s is %s on the host but %s in the cage", tool, hostVer, cagedVer), nil
	}
	return cagedVer, "", nil
}

func (s *session) probe(dir string, prod product.Product) (Toolchain, string, error) {
	var t Toolchain
	r, err := s.host("probe-git", dir, []string{"git", "--version"})
	if err != nil {
		return t, "", err
	}
	if !r.ok() {
		return t, fmt.Sprintf("git is not usable on the host: %s", r.failure()), nil
	}
	t.Git = strings.TrimSpace(r.Obs.Stdout)

	switch runtimeKind(prod) {
	case "generic":
		return t, "", nil
	case "go":
		ver, problem, err := s.probeRuntime(dir, []string{"go", "version"})
		t.Runtime = ver
		return t, problem, err
	case "python":
		ver, problem, err := s.probeRuntime(dir, []string{"python3", "--version"})
		t.Runtime = ver
		return t, problem, err
	case "rust":
		ver, problem, err := s.probeRuntime(dir, []string{"cargo", "--version"})
		t.Runtime = ver
		return t, problem, err
	case "bun":
		ver, problem, err := s.probeRuntime(dir, []string{"bun", "--version"})
		t.Runtime = ver
		return t, problem, err
	}

	type tool struct {
		name string
		into *string
	}
	if s.adapter != "docker" {
		for _, tool := range []tool{{"node", &t.Node}, {"npm", &t.NPM}} {
			r, err := s.host("probe-"+tool.name, dir, []string{tool.name, "--version"})
			if err != nil {
				return t, "", err
			}
			if !r.ok() {
				return t, fmt.Sprintf("%s is not usable on the host: %s", tool.name, r.failure()), nil
			}
			*tool.into = strings.TrimSpace(r.Obs.Stdout)
		}
		r, err := s.caged("probe-caged-node", dir, []string{"node", "--version"})
		if err != nil {
			return t, "", err
		}
		if !r.ok() {
			hint := "set T12_TOOLCHAIN_DIRS to the node install dir"
			if dirs, derr := SuggestToolchainDirs(); derr == nil && len(dirs) > 0 {
				hint = fmt.Sprintf("set T12_TOOLCHAIN_DIRS=%s", strings.Join(dirs, string(os.PathListSeparator)))
			}
			return t, fmt.Sprintf("node does not run inside the %s cage (%s); %s", r.Obs.Sandbox, r.failure(), hint), nil
		}
		t.CagedNode = strings.TrimSpace(r.Obs.Stdout)
		if t.CagedNode != t.Node {
			return t, fmt.Sprintf("node is %s on the host but %s in the cage", t.Node, t.CagedNode), nil
		}
		return t, "", nil
	}
	for _, tool := range []tool{{"node", &t.Node}, {"npm", &t.NPM}} {
		r, err := s.caged("probe-caged-"+tool.name, dir, []string{tool.name, "--version"})
		if err != nil {
			return t, "", err
		}
		if !r.ok() {
			return t, fmt.Sprintf("%s does not run in the docker image %s (%s); set cage_image in %s to an image with node and npm",
				tool.name, s.image, r.failure(), product.ProductPath), nil
		}
		*tool.into = strings.TrimSpace(r.Obs.Stdout)
	}
	t.CagedNode = t.Node
	return t, "", nil
}
