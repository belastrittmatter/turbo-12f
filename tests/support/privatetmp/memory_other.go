//go:build !linux

package privatetmp

// memoryBacked reports nothing off Linux: the host's temp dir is used as it is.
func memoryBacked(string) bool { return true }

func memoryFolder() string { return "" }
