package cli

import (
	"slices"
	"testing"
)

func TestPreviewEnvArgsKeepValuesOutOfTheArgumentList(t *testing.T) {
	flags, environ := previewEnvArgs(map[string]string{"B_KEY": "two-value", "A_KEY": "one-value"})
	if !slices.Equal(flags, []string{"-e", "A_KEY", "-e", "B_KEY"}) {
		t.Fatalf("flags = %v: names only, sorted", flags)
	}
	if !slices.Equal(environ, []string{"A_KEY=one-value", "B_KEY=two-value"}) {
		t.Fatalf("environ = %v", environ)
	}
	if flags, environ := previewEnvArgs(nil); flags != nil || environ != nil {
		t.Fatalf("no variables = %v %v", flags, environ)
	}
}
