//go:build !linux

package sandbox

import (
	"errors"
	"os"
	"sync"
)

// MinCageABI is the oldest Landlock ABI the builder's cage runs on.
const MinCageABI = 5

// LandlockABI is 0 off Linux: there is no Landlock, so verification needs the Docker sandbox.
var LandlockABI = sync.OnceValue(func() int { return 0 })

func LandlockAvailable() bool { return false }

// Policy is one cage; it cannot be applied off Linux.
type Policy struct {
	Writable []string `json:"writable"`
	ReadOnly []string `json:"read_only,omitempty"`
	Network  bool     `json:"network,omitempty"`
}

// CagedArgv refuses: there is no Landlock off Linux.
func CagedArgv(Policy, []string) ([]string, error) {
	return nil, errors.New("the Landlock cage needs Linux; use the docker sandbox")
}

// Self is the running executable.
func Self() (string, error) { return os.Executable() }
