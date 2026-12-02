package contextcreator

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"

	factory "github.com/huyle-gradion/turbo-12f/assets"
)

type PromptInfo struct {
	File    string `json:"file"`
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

var PromptFiles = []string{CreatorSystemFile, creatorTurnFile, SpecSystemFile, specTurnFile, builderSystemFile, builderTurnFile, compareSystemFile, compareTurnFile}

var versionRe = regexp.MustCompile(`^Version: (\d+)$`)

func ParsePrompt(file string, data []byte) (PromptInfo, error) {
	lines := strings.SplitN(string(data), "\n", 4)
	if len(lines) < 3 || !strings.HasPrefix(lines[0], "# ") || lines[1] != "" {
		return PromptInfo{}, fmt.Errorf("%s: the first line must be a title (`# ...`) and the second empty", file)
	}
	m := versionRe.FindStringSubmatch(lines[2])
	if m == nil {
		return PromptInfo{}, fmt.Errorf("%s: the third line must be `Version: N` (right after the title), not %q", file, lines[2])
	}
	n, _ := strconv.Atoi(m[1])
	sum := sha256.Sum256(data)
	return PromptInfo{File: file, Version: n, SHA256: hex.EncodeToString(sum[:])}, nil
}

func ReadPrompts(fsys fs.FS, files []string) ([]PromptInfo, error) {
	var out []PromptInfo
	for _, f := range files {
		data, err := fs.ReadFile(fsys, f)
		if err != nil {
			return nil, fmt.Errorf("the factory has no %s: %v", f, err)
		}
		info, err := ParsePrompt(f, data)
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, nil
}

type SchemaInfo struct {
	Tool    string `json:"tool"`
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

type Config struct {
	Version string            `json:"version"`
	Hash    string            `json:"hash"`
	Prompts []PromptInfo      `json:"prompts"`
	Schemas []SchemaInfo      `json:"schemas"`
	Models  map[string]string `json:"models"`
}

func ConfigHash(prompts []PromptInfo, schemas []SchemaInfo) string {
	var lines []string
	for _, p := range prompts {
		lines = append(lines, "prompt "+p.File+" "+p.SHA256)
	}
	for _, s := range schemas {
		lines = append(lines, fmt.Sprintf("schema %s v%d %s", s.Tool, s.Version, s.SHA256))
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n") + "\n"))
	return hex.EncodeToString(sum[:])
}

func CurrentConfig(model string) (Config, error) {
	prompts, err := ReadPrompts(factory.Files, PromptFiles)
	if err != nil {
		return Config{}, err
	}
	var schemas []SchemaInfo
	for _, t := range Tools() {
		schemas = append(schemas, SchemaInfo{Tool: t.Name, Version: t.Version, SHA256: t.Hash()})
	}
	hash := ConfigHash(prompts, schemas)
	return Config{Version: configVersion(hash[:12], model), Hash: hash, Prompts: prompts, Schemas: schemas,
		Models: map[string]string{}}, nil
}

func (c Config) promptOf(file string) PromptInfo {
	for _, p := range c.Prompts {
		if p.File == file {
			return p
		}
	}
	return PromptInfo{File: file}
}

func configVersion(hash12, model string) string {
	if model == "" {
		model = "default"
	}
	return "t12-cc@" + hash12 + "/" + model
}
