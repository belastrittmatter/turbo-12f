package handler

import (
	"net/http"

	"github.com/huyle-gradion/turbo-12f/pkg/cloudapi"
)

func Handler(w http.ResponseWriter, r *http.Request) {
	cloudapi.Handler(w, r)
}
