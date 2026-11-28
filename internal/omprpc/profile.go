package omprpc

import "os"

const WorkerProfile = "t12-worker"

// HostProfile: "default" is omp's own default profile, for a host whose model sign-in lives there.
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
