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

// PromptInfo identifies one prompt file as a session used it: the file, the `Version: N` line it carries
// right after its title, and the SHA-256 of its bytes. The version is for people (bump it when you change the
// file; a test holds the table), the hash is what the state records.
type PromptInfo struct {
	File    string `json:"file"`
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

// PromptFiles are every prompt of the Context creator: system prompts and the templates of their inputs.
var PromptFiles = []string{CreatorSystemFile, creatorTurnFile, SpecSystemFile, specTurnFile, builderSystemFile, builderTurnFile, compareSystemFile, compareTurnFile}

var versionRe = regexp.MustCompile(`^Version: (\d+)$`)

// ParsePrompt reads a prompt file's version: its first line is the title (`# ...`), its second is empty and its
// third is `Version: N`, the same in every file.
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

// ReadPrompts reads and identifies the prompts in files from fsys (the embedded prompts of the factory).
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

// SchemaInfo identifies one host tool's schema.
type SchemaInfo struct {
	Tool    string `json:"tool"`
	Version int    `json:"version"`
	SHA256  string `json:"sha256"`
}

// Config is what produced a conversation's results: every prompt, every tool schema, the hash of them all and
// the model each role ran on.
type Config struct {
	// Version is the factory_config_version: t12-cc@<12 hex of Hash>/<model>.
	Version string            `json:"version"`
	Hash    string            `json:"hash"`
	Prompts []PromptInfo      `json:"prompts"`
	Schemas []SchemaInfo      `json:"schemas"`
	Models  map[string]string `json:"models"`
}

// ConfigHash is the hash of every prompt and tool schema: the SHA-256 over their names and hashes in name order.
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

// CurrentConfig reads the prompts and schemas of this build. model is the --omp-model ("" is the default).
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

// promptOf is the prompt of a file in this build's config.
func (c Config) promptOf(file string) PromptInfo {
	for _, p := range c.Prompts {
		if p.File == file {
			return p
		}
	}
	return PromptInfo{File: file}
}

// configVersion is the version string of a Context creator configuration: `t12-cc@<12 hex of the hash of every
// prompt and tool schema it uses>/<model>`. state.json keeps it, so a conversation names the exact prompts it
// came from.
func configVersion(hash12, model string) string {
	if model == "" {
		model = "default"
	}
	return "t12-cc@" + hash12 + "/" + model
}
