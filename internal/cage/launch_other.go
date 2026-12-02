//go:build !linux

package cage

import "errors"

type namespaced struct{}

func (namespaced) Launch(Plan) (int, error) {
	return 0, errors.New("refusing to start: the cage needs Linux; use the docker sandbox")
}
