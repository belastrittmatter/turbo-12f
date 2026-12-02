package envname

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	pattern          = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	reservedPrefixes = []string{"XDG_", "GIT_", "T12_", "LD_", "DYLD_", "NODE_OPTIONS"}
	reservedNames    = []string{"HOME", "TMPDIR", "PATH", "GOCACHE", "GOENV", "GOFLAGS", "SHELL", "USER", "PWD"}
)

func Valid(name string) error {
	if !pattern.MatchString(name) {
		return errors.New("a variable name starts with a letter or underscore and holds letters, digits and underscores (at most 128)")
	}
	upper := strings.ToUpper(name)
	if slices.Contains(reservedNames, upper) {
		return fmt.Errorf("%s is set by the factory's sandbox and cannot be changed here", name)
	}
	for _, p := range reservedPrefixes {
		if strings.HasPrefix(upper, p) {
			return fmt.Errorf("%s is reserved for the factory's own sandbox", name)
		}
	}
	return nil
}
