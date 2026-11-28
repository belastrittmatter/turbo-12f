package catalogue

import "embed"

//go:embed *.json all:templates
var Files embed.FS
