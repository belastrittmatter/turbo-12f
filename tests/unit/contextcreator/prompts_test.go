package contextcreator_test

import (
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	factory "github.com/huyle-gradion/turbo-12f/assets"
	"github.com/huyle-gradion/turbo-12f/internal/contextcreator"
)

// lockedPrompts holds each prompt file's version and the first 12 hex of its hash. A prompt is owned and
// versioned (factor 2): changing one means bumping the `Version: N` line in the file AND this table, so the
// change is deliberate and the version in state.json means something. This test fails with the new values.
var lockedPrompts = map[string]struct {
	version int
	hash12  string
}{
	"prompts/context-creator.md":          {5, "bee19a9702e5"},
	"prompts/context-creator-turn.md":     {5, "67d3169aa7b9"},
	"prompts/context-spec-writer.md":      {1, "63a4c8d3de91"},
	"prompts/context-spec-writer-turn.md": {1, "498a4e1be5ea"},
	"prompts/context-builder.md":          {1, "c924c3643a91"},
	"prompts/context-builder-turn.md":     {1, "0c44f89260bc"},
	"prompts/context-compare.md":          {1, "1afc4f2bef5c"},
	"prompts/context-compare-turn.md":     {1, "5d72453c3d25"},
}

func TestEveryPromptCarriesAVersionLineAndChangingOneNeedsABump(t *testing.T) {
	t.Parallel()
	infos, err := contextcreator.ReadPrompts(factory.Files, contextcreator.PromptFiles)
	if err != nil {
		t.Fatal(err)
	}
	if len(infos) != len(lockedPrompts) {
		t.Fatalf("%d prompts, the table has %d", len(infos), len(lockedPrompts))
	}
	for _, p := range infos {
		want, ok := lockedPrompts[p.File]
		if !ok {
			t.Errorf("%s is not in the table", p.File)
			continue
		}
		switch {
		case p.SHA256[:12] != want.hash12 && p.Version <= want.version:
			t.Errorf("%s changed but its `Version: N` line did not: bump it above %d, then set {N, %q} in lockedPrompts", p.File, want.version, p.SHA256[:12])
		case p.Version != want.version || p.SHA256[:12] != want.hash12:
			t.Errorf("%s is version %d with hash %s; set {%d, %q} in lockedPrompts", p.File, p.Version, p.SHA256[:12], p.Version, p.SHA256[:12])
		}
	}
}

func TestAPromptWithoutTheVersionLineRightAfterItsTitleIsRefused(t *testing.T) {
	t.Parallel()
	for name, text := range map[string]string{
		"no title":         "Version: 1\n\nbody\n",
		"no blank line":    "# T\nVersion: 1\n\nbody\n",
		"no version":       "# T\n\nbody\n",
		"version too late": "# T\n\nbody\nVersion: 1\n",
		"not a number":     "# T\n\nVersion: one\n",
		"lower case":       "# T\n\nversion: 1\n",
	} {
		if _, err := contextcreator.ParsePrompt("p.md", []byte(text)); err == nil || !strings.Contains(err.Error(), "p.md:") {
			t.Errorf("%s: %v", name, err)
		}
	}
	info, err := contextcreator.ParsePrompt("p.md", []byte("# T\n\nVersion: 7\n\nbody\n"))
	if err != nil || info.Version != 7 || len(info.SHA256) != 64 {
		t.Errorf("%+v %v", info, err)
	}
}

func TestTheHashOfAPromptSetFollowsTheContentOfEveryPromptAndSchema(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"a.md": {Data: []byte("# A\n\nVersion: 1\n\nbody\n")}, "b.md": {Data: []byte("# B\n\nVersion: 2\n\nbody\n")}}
	first, err := contextcreator.ReadPrompts(fsys, []string{"a.md", "b.md"})
	if err != nil {
		t.Fatal(err)
	}
	schemas := []contextcreator.SchemaInfo{{Tool: "turn", Version: 1, SHA256: "aa"}}
	base := contextcreator.ConfigHash(first, schemas)
	if again := contextcreator.ConfigHash([]contextcreator.PromptInfo{first[1], first[0]}, schemas); again != base {
		t.Error("the hash depends on the order of the prompts")
	}
	fsys["b.md"] = &fstest.MapFile{Data: []byte("# B\n\nVersion: 2\n\nbody changed\n")}
	second, _ := contextcreator.ReadPrompts(fsys, []string{"a.md", "b.md"})
	if contextcreator.ConfigHash(second, schemas) == base {
		t.Error("the hash did not change with a prompt's text")
	}
	if contextcreator.ConfigHash(first, []contextcreator.SchemaInfo{{Tool: "turn", Version: 2, SHA256: "aa"}}) == base ||
		contextcreator.ConfigHash(first, []contextcreator.SchemaInfo{{Tool: "turn", Version: 1, SHA256: "bb"}}) == base {
		t.Error("the hash did not change with a schema")
	}
	if _, err := contextcreator.ReadPrompts(fsys, []string{"missing.md"}); err == nil || !strings.Contains(err.Error(), "missing.md") {
		t.Errorf("missing prompt: %v", err)
	}
}

func TestBenchVersionPrintsTheConfigVersionOfThisBuild(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{})
	c := &cli{t: t, g: g}
	if code := c.run("", "bench-version"); code != 0 || !regexp.MustCompile(`^t12-cc@[0-9a-f]{12}/default\n$`).MatchString(c.stdout.String()) {
		t.Fatalf("bench-version: %d %q %s", code, c.stdout.String(), c.stderr.String())
	}
	plain := c.stdout.String()
	// Flags may come before the command: FactoryBench runs `<argv> bench-version`.
	if code := c.run("", "--omp-model", "anthropic/m", "bench-version"); code != 0 || !strings.HasSuffix(c.stdout.String(), "/anthropic/m\n") ||
		!strings.HasPrefix(c.stdout.String(), strings.TrimSuffix(plain, "/default\n")) {
		t.Errorf("with a model: %d %q %s", code, c.stdout.String(), c.stderr.String())
	}
	cfg, err := contextcreator.CurrentConfig("")
	if err != nil || cfg.Version+"\n" != plain || cfg.Hash[:12] != strings.TrimSuffix(strings.TrimPrefix(plain, "t12-cc@"), "/default\n") {
		t.Errorf("config %+v %v", cfg, err)
	}
}

func TestStateAndStatusRecordThePromptsSchemasAndModelsOfAConversation(t *testing.T) {
	t.Parallel()
	g := newRig(t, rigOptions{opts: func(o *contextcreator.Options) { o.Model = "m1" }})
	id := g.start()
	g.toReady(id)
	st := g.state(id)
	cfg, _ := contextcreator.CurrentConfig("m1")
	if st.Config.Version != cfg.Version || st.Config.Hash != cfg.Hash || len(st.Config.Prompts) != len(contextcreator.PromptFiles) {
		t.Errorf("config %+v, want %s", st.Config, cfg.Version)
	}
	for _, role := range []string{"turn", "spec-writer", "builder", "comparison"} {
		if st.Config.Models[role] != "fake-model" {
			t.Errorf("model of %s: %v", role, st.Config.Models)
		}
	}
	for _, u := range st.Usage {
		if u.Prompt.SHA256 == "" || u.Prompt.Version < 1 {
			t.Errorf("a session does not name its prompt: %+v", u)
		}
	}
	if st.Usage[0].Prompt.File != "prompts/context-creator.md" || st.Usage[5].Prompt.File != "prompts/context-spec-writer.md" || st.Usage[6].Prompt.File != "prompts/context-builder.md" {
		t.Errorf("prompt files: %q %q %q", st.Usage[0].Prompt.File, st.Usage[5].Prompt.File, st.Usage[6].Prompt.File)
	}
	g.Out.Reset()
	if err := g.engine().Status(id); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"config:    " + cfg.Version, "prompt   prompts/context-creator.md", " v1  ", "schema   contact_person", "model    builder", "fake-model"} {
		if !strings.Contains(g.Out.String(), want) {
			t.Errorf("status lacks %q:\n%s", want, g.Out)
		}
	}
}

// lockedSchemas is the same for the host tools' schemas: one versioned JSON schema per tool (factor 4).
var lockedSchemas = map[string]struct {
	version int
	hash12  string
}{
	"contact_person": {5, "049c961c0114"},
	"change":         {1, "156e7e0716b2"},
	"tests":          {1, "aba091377fc1"},
	"verdicts":       {1, "4551a5451305"},
	"read_file":      {1, "85a57d8d1c8b"},
}

func TestEverySchemaIsVersionedAndChangingOneNeedsABump(t *testing.T) {
	t.Parallel()
	tools := contextcreator.Tools()
	if len(tools) != len(lockedSchemas) {
		t.Fatalf("%d tools, the table has %d", len(tools), len(lockedSchemas))
	}
	for _, tool := range tools {
		want, ok := lockedSchemas[tool.Name]
		if !ok {
			t.Errorf("tool %s is not in the table", tool.Name)
			continue
		}
		switch {
		case tool.Hash()[:12] != want.hash12 && tool.Version <= want.version:
			t.Errorf("schema %s changed but its version did not: bump the schema version constant above %d, then set {N, %q} in lockedSchemas",
				tool.Name, want.version, tool.Hash()[:12])
		case tool.Version != want.version || tool.Hash()[:12] != want.hash12:
			t.Errorf("schema %s is version %d with hash %s; set {%d, %q} in lockedSchemas", tool.Name, tool.Version, tool.Hash()[:12], tool.Version, tool.Hash()[:12])
		}
		if def := tool.Def(); !strings.Contains(def["description"].(string), "(schema v") || def["parameters"] == nil || def["name"] != tool.Name {
			t.Errorf("definition of %s: %v", tool.Name, def)
		}
	}
}
