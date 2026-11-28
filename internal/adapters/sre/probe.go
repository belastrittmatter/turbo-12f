package sre

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	core "github.com/huyle-gradion/turbo-12f/internal/roles/sre"
)

const Timeout = 10 * time.Second

func Main(args []string, env common.Env) int {
	if len(args) == 0 || args[0] != "probe" {
		fmt.Fprintln(env.Stderr, "usage: t12-adapter sre probe --url URL")
		return 2
	}
	fs := flag.NewFlagSet("sre probe", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	url := fs.String("url", "", "what to GET")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	target := strings.TrimSpace(*url)
	if target == "" {
		fmt.Fprintln(env.Stderr, "t12-adapter sre probe: --url is required")
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintln(env.Stderr, "usage: t12-adapter sre probe --url URL")
		return 2
	}
	client := env.HTTP
	if client == nil {
		client = &http.Client{Timeout: Timeout}
	}
	p := core.Probe{At: time.Now().UTC(), URL: target}
	started := time.Now()
	resp, err := client.Get(target)
	if err != nil {
		p.Error = err.Error()
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		p.Status = resp.StatusCode
	}
	p.MS = time.Since(started).Milliseconds()
	if err := json.NewEncoder(env.Stdout).Encode(p); err != nil {
		return 1
	}
	return 0
}
