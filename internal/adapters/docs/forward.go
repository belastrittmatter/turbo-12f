package docs

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	core "github.com/huyle-gradion/turbo-12f/internal/docs"
)

const Upstream = "https://mcp.context7.com/mcp"

type Forwarder struct {
	Upstream string
	Key      string
	Log      string
	HTTP     *http.Client
	Now      func() time.Time
	mu       sync.Mutex
}

type rpc struct {
	ID     json.RawMessage
	Method string
	Params struct {
		Name      string
		Arguments map[string]any
	}
}

// parse reads a message through exact-key maps: a struct decode matches keys case-insensitively, so
// `{"method":"resources/read","METHOD":"ping"}` would pass the filter as ping while the upstream, which reads the
// exact key, sees resources/read.
func parse(body []byte) (rpc, bool) {
	var raw map[string]json.RawMessage
	var m rpc
	if json.Unmarshal(body, &raw) != nil || json.Unmarshal(raw["method"], &m.Method) != nil || m.Method == "" {
		return rpc{}, false
	}
	m.ID = raw["id"]
	var params map[string]json.RawMessage
	if p, ok := raw["params"]; ok && json.Unmarshal(p, &params) != nil {
		return rpc{}, false
	}
	if n, ok := params["name"]; ok && json.Unmarshal(n, &m.Params.Name) != nil {
		return rpc{}, false
	}
	if a, ok := params["arguments"]; ok && json.Unmarshal(a, &m.Params.Arguments) != nil {
		return rpc{}, false
	}
	return m, true
}

func allowed(m rpc) (bool, string) {
	switch {
	case m.Method == "initialize", m.Method == "ping", m.Method == "tools/list", strings.HasPrefix(m.Method, "notifications/"):
		return true, ""
	case m.Method == "tools/call" && slices.Contains(core.Tools, m.Params.Name):
		return true, ""
	case m.Method == "tools/call":
		return false, fmt.Sprintf("tool %q is not one of %s", m.Params.Name, strings.Join(core.Tools, ", "))
	}
	return false, fmt.Sprintf("method %q is not forwarded", m.Method)
}

func (f *Forwarder) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/mcp" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "only POST /mcp", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	m, ok := parse(body)
	if !ok {
		http.Error(w, "one JSON-RPC message per POST", http.StatusBadRequest)
		return
	}
	start := f.now()
	if ok, why := allowed(m); !ok {
		if m.Method == "tools/call" {
			f.log(core.Call{Tool: m.Params.Name, Args: m.Params.Arguments, Status: "refused"}, start)
		}
		if len(m.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": map[string]any{"code": -32601, "message": why}})
		return
	}
	up, err := http.NewRequestWithContext(r.Context(), http.MethodPost, f.Upstream, bytes.NewReader(body))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	up.Header.Set("Content-Type", "application/json")
	up.Header.Set("Accept", cmp.Or(r.Header.Get("Accept"), "application/json, text/event-stream"))
	for _, h := range []string{"Mcp-Session-Id", "Mcp-Protocol-Version"} {
		if v := r.Header.Get(h); v != "" {
			up.Header.Set(h, v)
		}
	}
	if f.Key != "" {
		up.Header.Set("Authorization", "Bearer "+f.Key)
	}
	client := f.HTTP
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	resp, err := client.Do(up)
	if err != nil {
		if m.Method == "tools/call" {
			f.log(core.Call{Tool: m.Params.Name, Args: m.Params.Arguments, Status: "unreachable"}, start)
		}
		http.Error(w, "context7 is unreachable", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	out, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		http.Error(w, "context7 reply cut short", http.StatusBadGateway)
		return
	}
	ctype := resp.Header.Get("Content-Type")
	switch m.Method {
	case "tools/list":
		if resp.StatusCode == http.StatusOK {
			out = eachMessage(out, ctype, onlyAllowedTools)
		}
	case "tools/call":
		status := fmt.Sprintf("http-%d", resp.StatusCode)
		if resp.StatusCode == http.StatusOK {
			status = "ok"
			eachMessage(out, ctype, func(msg map[string]any) {
				if res, _ := msg["result"].(map[string]any); res != nil && res["isError"] == true {
					status = "tool-error"
				}
			})
		}
		f.log(core.Call{Tool: m.Params.Name, Args: m.Params.Arguments, Status: status}, start)
	}
	for _, h := range []string{"Content-Type", "Mcp-Session-Id"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(out)
}

func eachMessage(body []byte, ctype string, fn func(map[string]any)) []byte {
	edit := func(raw []byte) []byte {
		var msg map[string]any
		if json.Unmarshal(raw, &msg) != nil {
			return raw
		}
		fn(msg)
		b, err := json.Marshal(msg)
		if err != nil {
			return raw
		}
		return b
	}
	if !strings.HasPrefix(ctype, "text/event-stream") {
		return edit(body)
	}
	lines := bytes.Split(body, []byte("\n"))
	for i, l := range lines {
		if data, ok := bytes.CutPrefix(l, []byte("data: ")); ok {
			lines[i] = append([]byte("data: "), edit(data)...)
		}
	}
	return bytes.Join(lines, []byte("\n"))
}

func onlyAllowedTools(msg map[string]any) {
	res, _ := msg["result"].(map[string]any)
	tools, _ := res["tools"].([]any)
	if res == nil || tools == nil {
		return
	}
	kept := []any{}
	for _, t := range tools {
		if tm, _ := t.(map[string]any); tm != nil && slices.Contains(core.Tools, fmt.Sprint(tm["name"])) {
			kept = append(kept, t)
		}
	}
	res["tools"] = kept
}

func (f *Forwarder) now() time.Time {
	if f.Now != nil {
		return f.Now()
	}
	return time.Now()
}

func (f *Forwarder) log(c core.Call, start time.Time) {
	end := f.now()
	c.At = float64(start.UnixMilli()) / 1000
	c.Seconds = float64(end.Sub(start).Milliseconds()) / 1000
	line, err := json.Marshal(c)
	if err != nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	file, err := os.OpenFile(f.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		fmt.Fprintf(os.Stderr, "context7 forwarder: call log: %v\n", err)
		return
	}
	defer file.Close()
	_, _ = file.Write(append(line, '\n'))
}

func Main(args []string, env common.Env) int {
	if len(args) > 0 && args[0] == "call" {
		return mainCall(args[1:], env)
	}
	if len(args) == 0 || args[0] != "serve" {
		fmt.Fprintln(env.Stderr, "usage: t12-adapter context7 serve --socket PATH --log FILE [--upstream URL]\n"+
			"       t12-adapter context7 call --socket PATH --tool NAME < ARGS.json")
		return 2
	}
	fs := flag.NewFlagSet("context7 serve", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	socket := fs.String("socket", "", "unix socket to listen on")
	logPath := fs.String("log", "", "call log (JSON lines)")
	upstream := fs.String("upstream", Upstream, "context7's MCP endpoint")
	if err := fs.Parse(args[1:]); err != nil || *socket == "" || *logPath == "" {
		fmt.Fprintln(env.Stderr, "--socket and --log are required")
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := Serve(ctx, *socket, &Forwarder{Upstream: *upstream, Key: env.Getenv("CONTEXT7_API_KEY"), Log: *logPath, HTTP: env.HTTP}); err != nil {
		fmt.Fprintf(env.Stderr, "context7 forwarder: %v\n", err)
		return 1
	}
	return 0
}

// mainCall runs one tool through the forwarder on --socket: the arguments are a JSON object on stdin, the tool's text
// goes to stdout, and a failure (the tool's own error text included) goes to stderr with exit 1.
func mainCall(args []string, env common.Env) int {
	fs := flag.NewFlagSet("context7 call", flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	socket := fs.String("socket", "", "unix socket of the forwarder")
	tool := fs.String("tool", "", "the context7 tool to run")
	if err := fs.Parse(args); err != nil || *socket == "" || *tool == "" {
		fmt.Fprintln(env.Stderr, "--socket and --tool are required")
		return 2
	}
	in := env.Stdin
	if in == nil {
		in = os.Stdin
	}
	var toolArgs map[string]any
	if err := json.NewDecoder(in).Decode(&toolArgs); err != nil && !errors.Is(err, io.EOF) {
		fmt.Fprintf(env.Stderr, "context7 call: arguments on stdin are not a JSON object: %v\n", err)
		return 2
	}
	text, err := CallSocket(context.Background(), *socket, *tool, toolArgs)
	if err != nil {
		fmt.Fprintln(env.Stderr, err.Error())
		return 1
	}
	fmt.Fprint(env.Stdout, text)
	return 0
}

func Serve(ctx context.Context, socket string, f *Forwarder) error {
	_ = os.Remove(socket)
	l, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	if err := os.Chmod(socket, 0o600); err != nil {
		l.Close()
		return err
	}
	srv := &http.Server{Handler: f, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shut, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(shut)
	}()
	if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
