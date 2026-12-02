package hosting

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/runner"
)

// The operations `t12-adapter hosting call` serves, one per Ops method.
const (
	opDeployCloudflare = "cloudflare-deploy"
	opDeployVercel     = "vercel-deploy"
	opDeleteWorker     = "cloudflare-delete-worker"
	opDeleteD1         = "cloudflare-delete-d1"
	opDeleteVercel     = "vercel-delete-project"
	opHealth           = "health"
)

// call is one Ops call on the wire: the adapter reads it as JSON on stdin, so no token is ever on a command line.
type call struct {
	Op               string            `json:"op"`
	Cloudflare       CloudflareAccount `json:"cloudflare,omitzero"`
	Vercel           VercelAccount     `json:"vercel,omitzero"`
	CloudflareDeploy *CloudflareDeploy `json:"cloudflare_deploy,omitempty"`
	VercelDeploy     *VercelDeploy     `json:"vercel_deploy,omitempty"`
	Name             string            `json:"name,omitempty"`
	URL              string            `json:"url,omitempty"`
}

// reply is the adapter's answer. A deploy that fails part way still returns what it did (the D1 ids it created), so
// the result travels next to the error.
type reply struct {
	Cloudflare *CloudflareResult `json:"cloudflare,omitempty"`
	Vercel     *VercelResult     `json:"vercel,omitempty"`
	Error      string            `json:"error,omitempty"`
	// API is set when the error was a provider's refusal, so the caller can tell a 404 or a rejected token apart.
	API *APIError `json:"api,omitempty"`
}

func (r reply) err() error {
	switch {
	case r.API != nil:
		return r.API
	case r.Error != "":
		return errors.New(r.Error)
	}
	return nil
}

// Adapter makes the Ops calls in a `t12-adapter hosting call` process: the core links no HTTP client.
type Adapter struct {
	// Bin is the t12-adapter program; "" finds it next to this program, else on PATH.
	Bin string
	// Run replaces the process with a function of the request's JSON (a test serves it in-process).
	Run func(ctx context.Context, in []byte) ([]byte, error)
}

func (a Adapter) bin() (string, error) {
	if a.Bin != "" {
		return a.Bin, nil
	}
	if exe, err := os.Executable(); err == nil {
		p := filepath.Join(filepath.Dir(exe), "t12-adapter")
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	p, err := exec.LookPath("t12-adapter")
	if err != nil {
		return "", errors.New("hosting: t12-adapter is neither next to this program nor on PATH")
	}
	return p, nil
}

func (a Adapter) run(ctx context.Context, in []byte) ([]byte, error) {
	if a.Run != nil {
		return a.Run(ctx, in)
	}
	bin, err := a.bin()
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, "hosting", "call")
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("t12-adapter hosting call: %w: %s", err, runner.Scrub(strings.TrimSpace(stderr.String())))
	}
	return stdout.Bytes(), nil
}

func (a Adapter) do(ctx context.Context, c call) (reply, error) {
	in, err := json.Marshal(c)
	if err != nil {
		return reply{}, err
	}
	out, err := a.run(ctx, in)
	if err != nil {
		return reply{}, err
	}
	var r reply
	if err := json.Unmarshal(out, &r); err != nil {
		return reply{}, fmt.Errorf("t12-adapter hosting call: unreadable answer: %w", err)
	}
	return r, r.err()
}

func (a Adapter) DeployCloudflare(ctx context.Context, acct CloudflareAccount, d CloudflareDeploy) (CloudflareResult, error) {
	r, err := a.do(ctx, call{Op: opDeployCloudflare, Cloudflare: acct, CloudflareDeploy: &d})
	if r.Cloudflare == nil {
		return CloudflareResult{}, err
	}
	return *r.Cloudflare, err
}

func (a Adapter) DeployVercel(ctx context.Context, acct VercelAccount, d VercelDeploy) (VercelResult, error) {
	r, err := a.do(ctx, call{Op: opDeployVercel, Vercel: acct, VercelDeploy: &d})
	if r.Vercel == nil {
		return VercelResult{}, err
	}
	return *r.Vercel, err
}

func (a Adapter) DeleteWorker(ctx context.Context, acct CloudflareAccount, name string) error {
	_, err := a.do(ctx, call{Op: opDeleteWorker, Cloudflare: acct, Name: name})
	return err
}

func (a Adapter) DeleteD1ByName(ctx context.Context, acct CloudflareAccount, name string) error {
	_, err := a.do(ctx, call{Op: opDeleteD1, Cloudflare: acct, Name: name})
	return err
}

func (a Adapter) DeleteVercelProject(ctx context.Context, acct VercelAccount, name string) error {
	_, err := a.do(ctx, call{Op: opDeleteVercel, Vercel: acct, Name: name})
	return err
}

func (a Adapter) CheckHealth(ctx context.Context, siteURL string) error {
	_, err := a.do(ctx, call{Op: opHealth, URL: siteURL})
	return err
}

// Serve answers one Adapter call read from in with ops, writing the reply to out. The call's tokens are registered
// as secrets first, so no command output the calls print carries them. An error means no reply was written.
func Serve(ctx context.Context, ops Ops, in io.Reader, out io.Writer) error {
	var c call
	if err := json.NewDecoder(in).Decode(&c); err != nil {
		return fmt.Errorf("reading the call: %w", err)
	}
	runner.RegisterSecret(c.Cloudflare.Token)
	runner.RegisterSecret(c.Vercel.Token)
	var r reply
	var err error
	switch c.Op {
	case opDeployCloudflare:
		if c.CloudflareDeploy == nil {
			return errors.New("cloudflare-deploy needs cloudflare_deploy")
		}
		var res CloudflareResult
		res, err = ops.DeployCloudflare(ctx, c.Cloudflare, *c.CloudflareDeploy)
		r.Cloudflare = &res
	case opDeployVercel:
		if c.VercelDeploy == nil {
			return errors.New("vercel-deploy needs vercel_deploy")
		}
		var res VercelResult
		res, err = ops.DeployVercel(ctx, c.Vercel, *c.VercelDeploy)
		r.Vercel = &res
	case opDeleteWorker:
		err = ops.DeleteWorker(ctx, c.Cloudflare, c.Name)
	case opDeleteD1:
		err = ops.DeleteD1ByName(ctx, c.Cloudflare, c.Name)
	case opDeleteVercel:
		err = ops.DeleteVercelProject(ctx, c.Vercel, c.Name)
	case opHealth:
		err = ops.CheckHealth(ctx, c.URL)
	default:
		return fmt.Errorf("no operation %q", c.Op)
	}
	if err != nil {
		r.Error = runner.Scrub(err.Error())
		if ae := (*APIError)(nil); errors.As(err, &ae) {
			scrubbed := *ae
			scrubbed.Message = runner.Scrub(ae.Message)
			r.API = &scrubbed
		}
	}
	return json.NewEncoder(out).Encode(r)
}
