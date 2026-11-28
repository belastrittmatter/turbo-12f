package mutate_test

import (
	"path/filepath"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/sandbox"
	"github.com/huyle-gradion/turbo-12f/tests/support/exefile"
)

// fakeDocker puts a `docker` script first on PATH: `info` succeeds, and
// `image inspect <name>` succeeds only for the image "present:1".
func fakeDocker(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	script := "#!/bin/sh\ncase \"$1 $2 $3\" in\n  'info  ') exit 0;;\n  'image inspect present:1') exit 0;;\nesac\nexit 1\n"
	if err := exefile.Write(filepath.Join(bin, "docker"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
}

func TestTheHostSeesDockerAndAnImageOnlyWhenTheCommandSaysSo(t *testing.T) {
	fakeDocker(t)
	if !sandbox.OSHost.DockerAvailable() {
		t.Error("`docker info` succeeds, yet Docker is reported unavailable")
	}
	if !sandbox.OSHost.DockerImagePresent("present:1") {
		t.Error("`docker image inspect` succeeds, yet the image is reported missing")
	}
	if sandbox.OSHost.DockerImagePresent("absent:1") {
		t.Error("`docker image inspect` fails, yet the image is reported present")
	}
}

func TestTheHostSeesNoDockerWhenThereIsNoDockerBinary(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if sandbox.OSHost.DockerAvailable() || sandbox.OSHost.DockerImagePresent("present:1") {
		t.Error("no docker on PATH, yet the host reports Docker")
	}
}
