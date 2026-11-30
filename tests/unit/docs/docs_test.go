package docs_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	fwd "github.com/huyle-gradion/turbo-12f/internal/adapters/docs"
	"github.com/huyle-gradion/turbo-12f/internal/docs"
	"github.com/huyle-gradion/turbo-12f/internal/omprpc"
)

type upstream struct {
	got  []string
	auth []string
}

func (u *upstream) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var m struct {
		Method string `json:"method"`
		Params struct {
			Name string `json:"name"`
		} `json:"params"`
	}
	_ = json.Unmarshal(body, &m)
	u.got = append(u.got, m.Method+" "+m.Params.Name)
	u.auth = append(u.auth, r.Header.Get("Authorization"))
	w.Header().Set("Content-Type", "text/event-stream")
	switch {
	case m.Method == "tools/list":
		io.WriteString(w, `event: message`+"\n"+`data: {"jsonrpc":"2.0","id":1,"result":{"tools":[{"name":"resolve-library-id"},{"name":"query-docs"},{"name":"delete-account"}]}}`+"\n\n")
	case m.Params.Name == "query-docs":
		io.WriteString(w, `event: message`+"\n"+`data: {"jsonrpc":"2.0","id":3,"result":{"isError":true,"content":[{"type":"text","text":"Invalid API key"}]}}`+"\n\n")
	default:
		io.WriteString(w, `event: message`+"\n"+`data: {"jsonrpc":"2.0","id":2,"result":{"content":[{"type":"text","text":"/honojs/hono"}]}}`+"\n\n")
	}
}

func post(t *testing.T, f http.Handler, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer from-the-session")
	rec := httptest.NewRecorder()
	f.ServeHTTP(rec, req)
	return rec
}

func TestTheForwarderPassesOnlyTheTwoDocsToolsAndLogsEveryCall(t *testing.T) {
	up := &upstream{}
	srv := httptest.NewServer(up)
	defer srv.Close()
	log := filepath.Join(t.TempDir(), "calls.jsonl")
	f := &fwd.Forwarder{Upstream: srv.URL, Key: "ctx7sk-factory", Log: log}

	list := post(t, f, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	if !strings.Contains(list.Body.String(), "query-docs") || strings.Contains(list.Body.String(), "delete-account") {
		t.Fatalf("tools/list reply %q: want the two docs tools only", list.Body.String())
	}
	post(t, f, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"resolve-library-id","arguments":{"libraryName":"hono"}}}`)
	post(t, f, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"query-docs","arguments":{"libraryId":"/honojs/hono","query":"signed cookie"}}}`)
	refused := post(t, f, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"delete-account","arguments":{}}}`)
	if !strings.Contains(refused.Body.String(), `"code":-32601`) {
		t.Errorf("a third tool: %q, want a JSON-RPC refusal", refused.Body.String())
	}
	other := post(t, f, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":5,"method":"resources/list"}`)
	if !strings.Contains(other.Body.String(), `"code":-32601`) {
		t.Errorf("resources/list: %q, want a JSON-RPC refusal", other.Body.String())
	}
	if rec := post(t, f, http.MethodGet, "/mcp", ""); rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("GET /mcp: %d", rec.Code)
	}
	if rec := post(t, f, http.MethodPost, "/other", `{"jsonrpc":"2.0","id":6,"method":"ping"}`); rec.Code != http.StatusNotFound {
		t.Errorf("POST /other: %d", rec.Code)
	}

	if strings.Join(up.got, ",") != "tools/list ,tools/call resolve-library-id,tools/call query-docs" {
		t.Errorf("reached context7: %q", up.got)
	}
	for _, a := range up.auth {
		if a != "Bearer ctx7sk-factory" {
			t.Errorf("context7 saw Authorization %q, want the factory's key only", a)
		}
	}
	calls, err := docs.Calls(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := docs.Lines(calls)
	want := []string{"context7 find hono (ok)", "context7 /honojs/hono: signed cookie (tool-error)", "context7 delete-account (refused)"}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("docs lines\n%s\nwant\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestACaseVariantKeyCannotSmuggleAMethodOrToolPastTheFilter(t *testing.T) {
	t.Parallel()
	up := &upstream{}
	srv := httptest.NewServer(up)
	defer srv.Close()
	f := &fwd.Forwarder{Upstream: srv.URL, Key: "ctx7sk-factory", Log: filepath.Join(t.TempDir(), "calls.jsonl")}

	method := post(t, f, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":1,"method":"resources/read","METHOD":"ping"}`)
	tool := post(t, f, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"other-tool","Name":"query-docs","arguments":{}}}`)
	bare := post(t, f, http.MethodPost, "/mcp", `{"jsonrpc":"2.0","id":3,"METHOD":"ping"}`)
	if !strings.Contains(method.Body.String(), `"code":-32601`) || !strings.Contains(tool.Body.String(), `"code":-32601`) || bare.Code != http.StatusBadRequest {
		t.Errorf("method %q, tool %q, bare %d: want both refused and the bare key a bad request", method.Body.String(), tool.Body.String(), bare.Code)
	}
	if len(up.got) != 0 {
		t.Errorf("reached context7: %q, want nothing", up.got)
	}
}

func TestAForwarderThatCannotStartLeavesTheSessionWithoutDocsAndSaysSo(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	s := docs.Open(true, filepath.Join(t.TempDir(), "calls.jsonl"))
	if s.Socket() != "" {
		t.Fatalf("socket %q with no forwarder", s.Socket())
	}
	if lines := s.Finish(); len(lines) != 1 || !strings.HasPrefix(lines[0], "context7 unavailable, no docs looked up") {
		t.Fatalf("lines %q", lines)
	}
	if off := docs.Open(false, "x"); off.Socket() != "" || off.Finish() != nil {
		t.Fatal("docs off still has a forwarder or lines")
	}
	if _, err := os.Stat("x"); err == nil {
		t.Fatal("docs off wrote a call log")
	}
}

func TestCallSocketAndAttachAgainstLiveForwarder(t *testing.T) {
	// The core makes the call through `t12-adapter context7 call`; build it and put it on PATH.
	bin := t.TempDir()
	if out, err := exec.Command("go", "build", "-o", bin, "../../../cmd/t12-adapter").CombinedOutput(); err != nil {
		t.Fatalf("build t12-adapter: %v\n%s", err, out)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	up := &upstream{}
	upSrv := httptest.NewServer(up)
	defer upSrv.Close()

	sockDir, err := os.MkdirTemp("/tmp", "t12dc-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockDir)
	sock := filepath.Join(sockDir, "c7.sock")

	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	logPath := filepath.Join(t.TempDir(), "calls.jsonl")
	srv := &http.Server{Handler: &fwd.Forwarder{Upstream: upSrv.URL, Key: "ctx7sk-factory", Log: logPath}}
	go func() { _ = srv.Serve(ln) }()
	defer func() { _ = srv.Close() }()

	got, err := docs.CallSocket(context.Background(), sock, "resolve-library-id", map[string]any{"libraryName": "hono"})
	if err != nil || got != "/honojs/hono" {
		t.Fatalf("CallSocket resolve-library-id = (%q, %v), want (/honojs/hono, nil)", got, err)
	}
	if _, err := docs.CallSocket(context.Background(), sock, "query-docs", map[string]any{"libraryId": "/honojs/hono", "query": "cookie"}); err == nil || !strings.Contains(err.Error(), "Invalid API key") {
		t.Fatalf("CallSocket query-docs error = %v, want Invalid API key", err)
	}
	if _, err := docs.CallSocket(context.Background(), sock, "delete-account", nil); err == nil {
		t.Fatal("CallSocket accepted disallowed tool name")
	}

	roleCalls := 0
	baseTool := map[string]any{"name": "analyzer_plan", "label": "analyzer_plan"}
	spec := omprpc.Spec{
		HostTools: []map[string]any{baseTool},
		OnCall: func(name string, args map[string]any) (bool, string, bool) {
			roleCalls++
			return true, "role:" + name, true
		},
	}
	docs.Attach(&spec, sock)
	if len(spec.HostTools) != 3 {
		t.Fatalf("HostTools count = %d, want 3", len(spec.HostTools))
	}
	if ok, msg, final := spec.OnCall("resolve-library-id", map[string]any{"libraryName": "hono"}); !ok || final || msg != "/honojs/hono" {
		t.Fatalf("Attach resolve-library-id = (%v, %q, %v)", ok, msg, final)
	}
	if ok, msg, final := spec.OnCall("query-docs", map[string]any{"libraryId": "/honojs/hono", "query": "cookie"}); !ok || final || !strings.Contains(msg, "context7 error:") {
		t.Fatalf("Attach query-docs = (%v, %q, %v), want ok=true final=false error message", ok, msg, final)
	}
	if ok, msg, final := spec.OnCall("analyzer_plan", nil); !ok || !final || msg != "role:analyzer_plan" || roleCalls != 1 {
		t.Fatalf("Attach pass-through = (%v, %q, %v, calls=%d)", ok, msg, final, roleCalls)
	}
}
