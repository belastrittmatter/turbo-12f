package ghapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A refused repo creation names the App permissions GitHub asks for, so the Operator knows which setting to change.
func TestForbiddenNamesTheMissingAppPermission(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Accepted-GitHub-Permissions", "administration=write; repository_creation=write")
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Resource not accessible by integration"}`))
	}))
	defer srv.Close()
	_, err := (&Client{Token: "t", BaseURL: srv.URL}).CreateRepo(context.Background(), "", "planner", true, false)
	if err == nil || !strings.Contains(err.Error(), "Resource not accessible by integration (the GitHub App needs: administration=write; repository_creation=write)") {
		t.Fatalf("err = %v", err)
	}
}

// A repository the factory creates has Actions turned on, so its CI workflow runs; a refusal keeps the new repository.
func TestCreatedRepositoryHasActionsTurnedOn(t *testing.T) {
	for _, refuse := range []bool{false, true} {
		var enabled string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/user/repos":
				_, _ = w.Write([]byte(`{"name":"planner","full_name":"ann/planner","default_branch":"main"}`))
			case r.Method == http.MethodPut && r.URL.Path == "/repos/ann/planner/actions/permissions":
				body, _ := io.ReadAll(r.Body)
				enabled = string(body)
				if refuse {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.WriteHeader(http.StatusNoContent)
			default:
				t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			}
		}))
		repo, err := (&Client{Token: "t", BaseURL: srv.URL}).CreateRepo(context.Background(), "", "planner", true, false)
		srv.Close()
		if err != nil || repo.FullName != "ann/planner" {
			t.Fatalf("refuse=%v: repo = %+v, err = %v", refuse, repo, err)
		}
		if !strings.Contains(enabled, `"enabled":true`) || !strings.Contains(enabled, `"allowed_actions":"all"`) {
			t.Fatalf("refuse=%v: actions permissions body = %q", refuse, enabled)
		}
	}
}
