package ghapi

import (
	"context"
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
