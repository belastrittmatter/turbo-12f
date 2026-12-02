package cli

import (
	"cmp"
	"flag"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/huyle-gradion/turbo-12f/internal/gitio"
	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/projectenv"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/roles/devops"
	"github.com/huyle-gradion/turbo-12f/internal/roles/release"
	"github.com/huyle-gradion/turbo-12f/internal/runner"
	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/internal/served"
)

func init() {
	commands["preview"] = command{"[--home DIR] --conversation ID [--ref main] [--port 8800]", cmdPreview}
}

// The project's server listens on the container's localhost, which a published port cannot reach: a few lines of
// Node, already in the image, forward from every address.
const previewForward = `node -e 'const n=require("net");n.createServer(c=>{const s=n.connect(%d,"127.0.0.1");` +
	`s.on("error",()=>c.destroy());c.on("error",()=>s.destroy());c.pipe(s).pipe(c)}).listen(%d,"0.0.0.0")' &` + "\n"

func cmdPreview(e env, set *flag.FlagSet, args []string) error {
	home := set.String("home", "", "state home (default $T12_HOME or ~/t12/home)")
	req := conversationFlag(set, "a conversation of the project to preview")
	ref := set.String("ref", "", "the branch to serve (default the project's main, what was released)")
	port := set.Int("port", 8800, "the local port to open in the browser (8790 is t12 ui's)")
	if err := parse(set, args, "conversation"); err != nil {
		return err
	}
	h, err := e.openHome(*home)
	if err != nil {
		return err
	}
	b, err := release.BoundOf(h, *req)
	if err != nil {
		return err
	}
	p := b.Project
	if *ref == "" {
		*ref = cmp.Or(p.Branches.Main, project.DefaultMainBranch)
	}
	if len(p.Commands.Serve) == 0 || p.ServeURL == "" {
		return fmt.Errorf("project %s has no serve command to preview", p.Name)
	}
	appPort, err := urlPort(p.ServeURL)
	if err != nil {
		return err
	}
	commit, err := gitio.Exec.RevParse(b.Repo, *ref)
	if err != nil {
		return fmt.Errorf("%s has no branch %s: %w", b.Repo, *ref, err)
	}
	slot := fmt.Sprintf("preview-%s-%d", p.Name, *port)
	wt := filepath.Join(h.Dir, "worktrees", slot)
	if _, err := os.Stat(wt); os.IsNotExist(err) {
		if _, err := gitio.Run(b.Repo, "worktree", "add", "-q", "--detach", wt, commit); err != nil {
			return err
		}
	} else if _, err := gitio.Run(wt, "checkout", "-q", "--detach", commit); err != nil {
		return err
	}
	if wt, err = filepath.EvalSymlinks(wt); err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "preview: %s at %s (%.12s); installing its dependencies\n", p.Name, *ref, commit)
	inst, err := devops.Install(h, devops.InstallSpec{Request: *req, Lane: "preview", Dir: wt, Image: p.CageImage, Command: p.Commands.Install})
	if err != nil {
		return err
	}
	if inst.Verdict != record.Pass {
		return fmt.Errorf("the dependency install did not pass; see `t12 report --detailed --home %s --conversation %s`", h.Dir, *req)
	}
	name := "t12-" + slot
	dockerEnv := sandbox.DockerClientEnv(os.Environ())
	rmDocker := func() {
		rm := exec.Command("docker", "rm", "-f", name)
		rm.Env = dockerEnv
		_ = rm.Run()
	}
	rmDocker()
	inner := appPort + 1
	script := fmt.Sprintf(previewForward, appPort, inner) + "exec " + served.ShellJoin(p.Commands.Serve)
	vars := map[string]string{}
	if err := projectenv.Open(h).InjectWithKeys(vars, p.Name, projectenv.Preview); err != nil {
		return err
	}
	envFlags, previewEnv := previewEnvArgs(vars)
	dockerArgs := []string{"run", "--rm", "--name", name, "-p", fmt.Sprintf("127.0.0.1:%d:%d", *port, inner),
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--pids-limit", strconv.Itoa(sandbox.ProcessHeadroom),
		"-v", wt + ":" + wt, "-w", wt, "--user", sandbox.ContainerUser(), "-e", "HOME=/tmp", "-e", "XDG_CONFIG_HOME=/tmp/.config"}
	dockerArgs = append(dockerArgs, envFlags...)
	dockerArgs = append(dockerArgs, "--entrypoint", "sh", p.CageImage, "-c", script)
	cmd := exec.Command("docker", dockerArgs...)
	cmd.Env = append(slices.Clone(dockerEnv), previewEnv...)
	out, errOut := runner.NewScrubWriter(e.stdout), runner.NewScrubWriter(e.stderr)
	defer out.Close()
	defer errOut.Close()
	cmd.Stdout, cmd.Stderr = out, errOut
	if err := cmd.Start(); err != nil {
		return err
	}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-stop
		rmDocker()
	}()
	fmt.Fprintf(e.stdout, "preview: open http://127.0.0.1:%d once the server says it is ready (Ctrl-C stops it)\n", *port)
	err = cmd.Wait()
	signal.Stop(stop)
	return err
}

// previewEnvArgs hands the project's preview variables to `docker run` by name only (`-e NAME`)
// and puts the values in the docker client's own environment, so no value is ever in an argument
// list that `ps` or a log would show.
func previewEnvArgs(vars map[string]string) (flags, environ []string) {
	for _, k := range slices.Sorted(maps.Keys(vars)) {
		flags = append(flags, "-e", k)
		environ = append(environ, k+"="+vars[k])
	}
	return flags, environ
}

func urlPort(u string) (int, error) {
	_, after, ok := strings.CutLast(u, ":")
	if !ok {
		return 0, fmt.Errorf("serve_url %q names no port", u)
	}
	n, err := strconv.Atoi(after)
	if err != nil {
		return 0, fmt.Errorf("serve_url %q: %w", u, err)
	}
	return n, nil
}
