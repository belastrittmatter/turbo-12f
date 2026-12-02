//go:build !linux

package sandbox

import (
	"errors"
	"os"
	"sync"
)

const MinCageABI = 5

var LandlockABI = sync.OnceValue(func() int { return 0 })

func LandlockAvailable() bool { return false }

type Policy struct {
	Writable []string `json:"writable"`
	ReadOnly []string `json:"read_only,omitempty"`
	Network  bool     `json:"network,omitempty"`
}

func CagedArgv(Policy, []string) ([]string, error) {
	return nil, errors.New("the Landlock cage needs Linux; use the docker sandbox")
}

func Self() (string, error) { return os.Executable() }
