package smoke

import (
	"context"
	"os"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/hosting"
)

func TestSmoke(t *testing.T) {
	a := hosting.Adapter{Bin: os.Getenv("ADAPTER")}
	err := a.CheckHealth(context.Background(), "http://127.0.0.1:1/")
	t.Logf("health on a closed port: %v", err)
	if err == nil {
		t.Fatal("want an error")
	}
	err = a.DeleteVercelProject(context.Background(), hosting.VercelAccount{Token: "bogus-smoke-token"}, "nothing-here-zz")
	t.Logf("vercel delete with a bogus token: %v (404? %v)", err, hosting.IsNotFound(err))
}
