package omprpc

import "os"

const WorkerProfile = "t12-worker"

func HostProfile() string {
	switch p := os.Getenv("T12_OMP_PROFILE"); p {
	case "":
		return WorkerProfile
	case "default":
		return ""
	default:
		return p
	}
}
