//go:build !linux

package cage

import "errors"

type namespaced struct{}

// Launch refuses: the cage is a Linux user and PID namespace under Landlock.
func (namespaced) Launch(Plan) (int, error) {
	return 0, errors.New("refusing to start: the cage needs Linux; use the docker sandbox")
}
