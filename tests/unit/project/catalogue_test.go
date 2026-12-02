package project_test

import (
	"encoding/json"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/huyle-gradion/turbo-12f/internal/project"
)

func TestEmbeddedWebBlogCatalogue(t *testing.T) {
	c, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != 3 || c.Type != "web-blog" {
		t.Fatalf("catalogue: %+v", c)
	}
	var ids []string
	for _, m := range c.MustHaves {
		ids = append(ids, m.ID)
	}
	if strings.Join(ids, ",") != "goal,users,pages,core-journey,look,out-of-scope" {
		t.Fatalf("must-haves: %v", ids)
	}
	for _, id := range []string{"stack", "tags", "rss", "admin-login", "interface", "fonts", "accessibility", "visual-baseline", "performance-html", "performance-weight", "edge-cases"} {
		d, ok := c.DefaultFor(id)
		if !ok {
			t.Fatalf("missing default %q", id)
		}
		if d.Question == "" || d.Default == "" || d.Reason == "" {
			t.Errorf("default %q is incomplete: %+v", id, d)
		}
	}
	stack, _ := c.DefaultFor("stack")
	if !strings.Contains(stack.Default, "React") || !strings.Contains(stack.Default, "Optics") || !strings.Contains(stack.Default, "Hono API") {
		t.Fatalf("the stack default must be a React app of Optics components on a Hono API: %+v", stack)
	}
	if a, _ := c.DefaultFor("accessibility"); !strings.Contains(a.Default, "WCAG 2.2") {
		t.Fatalf("accessibility: %+v", a)
	}
}

func TestEmbeddedCatalogueGivesAValidProjectAndTemplate(t *testing.T) {
	c, err := project.Embedded("web-blog")
	if err != nil {
		t.Fatal(err)
	}
	prod := c.NewProject("bakery")
	data, err := project.Marshal(prod)
	if err != nil {
		t.Fatal(err)
	}
	if _, problems := project.Parse(data, nil); len(problems) > 0 {
		t.Fatalf("the catalogue's project profile is invalid: %v", problems)
	}
	if prod.Name != "bakery" || prod.Type != "web-blog" || prod.Branches.Staging != "staging" {
		t.Fatalf("project: %+v", prod)
	}
	tpl, err := c.TemplateFS()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"package.json", "package-lock.json", "wrangler.jsonc", "index.html", "src/worker/index.ts", "src/client/App.tsx", "src/shared/routes.ts", "src/client/fonts.ts", "src/client/components/optics/button.tsx", "src/client/components/effects/SOURCES.md", ".gitignore"} {
		if _, err := fs.Stat(tpl, f); err != nil {
			t.Errorf("template lacks %s: %v", f, err)
		}
	}
	if _, err := fs.Stat(tpl, "node_modules"); err == nil {
		t.Error("the template must not carry node_modules")
	}
}

var fontName = regexp.MustCompile(`[A-Z][A-Za-z]*(?: [A-Z][A-Za-z]*)*`)

// Fonts with no fontsource package of their own. Their files come from the npm `geist` package, which has a Next.js peer
// dependency the template must not install, so the template ships the woff2 itself under src/client/fonts.
var geistPackageFonts = map[string]string{"geist-serif": "src/client/fonts/GeistSerifVF.woff2"}

// Names the catalogue uses for a font whose fontsource package is named differently.
var fontsourceSlug = map[string]string{"geist-sans": "geist"}

// The Context creator offers only the fonts the catalogue lists, and the Engineer has no network: every one of them
// must be a @fontsource package the template installs or a Geist file the template ships.
func TestEveryCatalogueFontShipsWithTheTemplate(t *testing.T) {
	for _, typ := range project.ProjectTypes {
		c, err := project.Embedded(typ)
		if err != nil {
			t.Fatal(err)
		}
		fonts, ok := c.DefaultFor("fonts")
		if !ok {
			t.Fatalf("%s has no fonts default", typ)
		}
		tpl, err := c.TemplateFS()
		if err != nil {
			t.Fatal(err)
		}
		data, err := fs.ReadFile(tpl, "package.json")
		if err != nil {
			t.Fatal(err)
		}
		var pkg struct {
			Dependencies map[string]string `json:"dependencies"`
		}
		if err := json.Unmarshal(data, &pkg); err != nil {
			t.Fatal(err)
		}
		texts := []string{fonts.Default}
		for _, a := range fonts.Alternatives {
			_, list, _ := strings.Cut(a, ":")
			texts = append(texts, list)
		}
		var names []string
		for _, text := range texts {
			names = append(names, fontName.FindAllString(text, -1)...)
		}
		if len(names) < 10 {
			t.Fatalf("%s: read only %v from the fonts default", typ, names)
		}
		for _, name := range names {
			slug := strings.ToLower(strings.ReplaceAll(name, " ", "-"))
			if file, ok := geistPackageFonts[slug]; ok {
				if _, err := fs.Stat(tpl, file); err != nil {
					t.Errorf("%s offers the font %q, but the template does not ship %s", typ, name, file)
				}
				continue
			}
			if alias, ok := fontsourceSlug[slug]; ok {
				slug = alias
			}
			if pkg.Dependencies["@fontsource/"+slug] == "" && pkg.Dependencies["@fontsource-variable/"+slug] == "" {
				t.Errorf("%s offers the font %q, but the template installs no @fontsource package for it", typ, name)
			}
		}
	}
}

func TestUnknownCatalogue(t *testing.T) {
	if _, err := project.Embedded("desktop-app"); err == nil {
		t.Fatal("a missing catalogue must be an error")
	}
	if _, err := project.Embedded("../etc"); err == nil {
		t.Fatal("a project type must be a slug")
	}
}

func catalogueFS(json string) fstest.MapFS {
	return fstest.MapFS{"web-blog.json": {Data: []byte(json)}, "tpl/package.json": {Data: []byte("{}")}}
}

const goodCatalogue = `{
  "type": "web-blog", "version": 2, "template": "tpl",
  "must_haves": [
    {"id":"goal","question":"q","why_ask":"w"},{"id":"users","question":"q","why_ask":"w"},
    {"id":"pages","question":"q","why_ask":"w","recommended":"r"},{"id":"core-journey","question":"q","why_ask":"w"},
    {"id":"look","question":"q","why_ask":"w","recommended":"r"},{"id":"out-of-scope","question":"q","why_ask":"w"}],
  "defaults": [{"id":"pages","topic":"pages","question":"q","default":"a","alternatives":["a","b"],"reason":"r"}]
}`

func TestCatalogueValidation(t *testing.T) {
	c, err := project.LoadCatalogue(catalogueFS(goodCatalogue), "web-blog")
	if err != nil || c.Version != 2 {
		t.Fatalf("good catalogue: %v %+v", err, c)
	}
	cases := []struct{ name, json, want string }{
		{"five must-haves", strings.Replace(goodCatalogue, `,{"id":"out-of-scope","question":"q","why_ask":"w"}`, "", 1), "must_haves must be exactly"},
		{"look with no recommendation", strings.Replace(goodCatalogue, `{"id":"look","question":"q","why_ask":"w","recommended":"r"}`, `{"id":"look","question":"q","why_ask":"w"}`, 1), `must-have "look" needs a recommended answer`},
		{"wrong type", strings.Replace(goodCatalogue, `"type": "web-blog"`, `"type": "web-app"`, 1), `type is "web-app"`},
		{"version zero", strings.Replace(goodCatalogue, `"version": 2`, `"version": 0`, 1), "version must be 1 or more"},
		{"duplicate default", strings.Replace(goodCatalogue, `"defaults": [`, `"defaults": [{"id":"pages","topic":"t","question":"q","default":"a","alternatives":["a","b"],"reason":"r"},`, 1), "used twice"},
		{"no reason", strings.Replace(goodCatalogue, `"reason":"r"`, `"reason":""`, 1), "needs topic, question, default and reason"},
		{"no alternative", strings.Replace(goodCatalogue, `"alternatives":["a","b"]`, `"alternatives":["a"]`, 1), "at least one alternative"},
		{"missing template", strings.Replace(goodCatalogue, `"template": "tpl"`, `"template": "nope"`, 1), "has no package.json"},
		{"not json", `{`, "unexpected"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := project.LoadCatalogue(catalogueFS(tc.json), "web-blog")
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestEveryShippedCatalogueLoadsAndOnlyDesktopCannotBeBuilt(t *testing.T) {
	for typ, buildable := range map[string]bool{"web-blog": true, "web-app": true, "web-3d": true, "freeform": true, "desktop": false} {
		c, err := project.Embedded(typ)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		if err := c.Buildable(); (err == nil) != buildable {
			t.Errorf("%s: buildable error %v, want buildable %t", typ, err, buildable)
		}
	}
}

var (
	tsCommentOrStringRe = regexp.MustCompile("(?s)\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|`(?:\\\\.|[^`\\\\])*`|/\\*.*?\\*/|//[^\\n]*")
	sideEffectImportRe  = regexp.MustCompile(`(?m)^\s*import\s+["']([^"']+)["']`)
	fromImportExportRe  = regexp.MustCompile(`(?m)^\s*(?:import|export)\s+(?:type\s+)?[\w$*,{}\s]+\s+from\s+["']([^"']+)["']`)
	dynamicImportSpecRe = regexp.MustCompile(`\bimport\s*\(\s*["']([^"']+)["']\s*\)`)
	effectsSourcesRowRe = regexp.MustCompile("(?m)^\\|\\s*`([^`]+\\.tsx)`\\s*\\|")
)

func extractTSImports(src string) []string {
	clean := tsCommentOrStringRe.ReplaceAllStringFunc(src, func(tok string) string {
		if strings.HasPrefix(tok, "//") || strings.HasPrefix(tok, "/*") {
			return " "
		}
		return tok
	})
	var out []string
	for _, re := range []*regexp.Regexp{sideEffectImportRe, fromImportExportRe, dynamicImportSpecRe} {
		for _, m := range re.FindAllStringSubmatch(clean, -1) {
			out = append(out, m[1])
		}
	}
	return out
}

func reachableTemplateFiles(files map[string]string, roots []string) map[string]bool {
	resolve := func(from, spec string) string {
		var base string
		switch {
		case strings.HasPrefix(spec, "@/"):
			base = "src/" + strings.TrimPrefix(spec, "@/")
		case strings.HasPrefix(spec, "."):
			base = path.Clean(path.Join(path.Dir(from), spec))
		default:
			return ""
		}
		for _, cand := range []string{base, base + ".ts", base + ".tsx", base + "/index.ts", base + "/index.tsx"} {
			if _, ok := files[cand]; ok {
				return cand
			}
		}
		return ""
	}
	seen := map[string]bool{}
	queue := append([]string(nil), roots...)
	for len(queue) > 0 {
		cur := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		for _, spec := range extractTSImports(files[cur]) {
			if dep := resolve(cur, spec); dep != "" && !seen[dep] {
				queue = append(queue, dep)
			}
		}
	}
	return seen
}

func TestExtractTSImportsHandlesExportBeforeSideEffectImport(t *testing.T) {
	t.Parallel()
	src := `
// import { ghost } from "@/client/components/optics/ghost"
export function App() {}
import "@/client/components/optics/button"
import { x } from "./bar"
const y = import ("./lazy")
`
	got := extractTSImports(src)
	for _, want := range []string{"@/client/components/optics/button", "./bar", "./lazy"} {
		if !slices.Contains(got, want) {
			t.Fatalf("missing %q in %v", want, got)
		}
	}
	if slices.Contains(got, "@/client/components/optics/ghost") {
		t.Fatalf("comment import leaked into %v", got)
	}
}

func TestBuildableTemplatesHaveNoUnreferencedClientModules(t *testing.T) {
	t.Parallel()
	checkedTemplates := map[string]bool{}
	for _, typ := range append(slices.Clone(project.ProjectTypes), "desktop") {
		c, err := project.Embedded(typ)
		if err != nil {
			t.Fatal(err)
		}
		if c.Buildable() != nil || checkedTemplates[c.Template] {
			continue
		}
		checkedTemplates[c.Template] = true
		tpl, err := c.TemplateFS()
		if err != nil {
			t.Fatal(err)
		}
		files := map[string]string{}
		var roots []string
		var clientModules []string
		var effectFiles []string
		err = fs.WalkDir(tpl, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			ext := path.Ext(p)
			if (ext != ".ts" && ext != ".tsx") || strings.HasSuffix(p, ".d.ts") {
				return nil
			}
			data, err := fs.ReadFile(tpl, p)
			if err != nil {
				return err
			}
			files[p] = string(data)
			switch {
			case p == "src/client/main.tsx" || p == "src/worker/index.ts" ||
				strings.HasPrefix(p, "test/") || strings.HasPrefix(p, "e2e/"):
				roots = append(roots, p)
			case strings.HasPrefix(p, "src/client/"):
				clientModules = append(clientModules, p)
			}
			if strings.HasPrefix(p, "src/client/components/effects/") {
				effectFiles = append(effectFiles, path.Base(p))
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		seen := reachableTemplateFiles(files, roots)
		for _, p := range clientModules {
			if !seen[p] {
				t.Errorf("%s: unreferenced client module %s", c.Template, p)
			}
		}
		sourcesData, err := fs.ReadFile(tpl, "src/client/components/effects/SOURCES.md")
		if err != nil && len(effectFiles) == 0 {
			continue
		}
		if err != nil {
			t.Fatalf("%s: read effects/SOURCES.md: %v", c.Template, err)
		}
		var docFiles []string
		for _, m := range effectsSourcesRowRe.FindAllStringSubmatch(string(sourcesData), -1) {
			docFiles = append(docFiles, m[1])
		}
		slices.Sort(effectFiles)
		slices.Sort(docFiles)
		if !slices.Equal(effectFiles, docFiles) {
			t.Errorf("%s: effects files %v != SOURCES.md rows %v", c.Template, effectFiles, docFiles)
		}
	}
}

// Both kinds below build in the same cage as the web templates, so their templates must carry what the factory's gates
// run: install from a lock file, the scripts the catalogue's commands call, the BDD e2e setup with a /healthz to wait
// for, a unit test, and the Playwright version the cage image holds.
func TestNewKindTemplatesCarryTheFactoryScaffolding(t *testing.T) {
	web, err := project.Embedded("web-app")
	if err != nil {
		t.Fatal(err)
	}
	webTpl, err := web.TemplateFS()
	if err != nil {
		t.Fatal(err)
	}
	playwrightPin := func(tpl fs.FS) string {
		data, err := fs.ReadFile(tpl, "package.json")
		if err != nil {
			t.Fatal(err)
		}
		var pkg struct {
			DevDependencies map[string]string `json:"devDependencies"`
		}
		if err := json.Unmarshal(data, &pkg); err != nil {
			t.Fatal(err)
		}
		return pkg.DevDependencies["@playwright/test"]
	}
	want := playwrightPin(webTpl)
	if want == "" {
		t.Fatal("the web template pins no Playwright version")
	}
	for _, typ := range []string{"web-3d", "freeform"} {
		t.Run(typ, func(t *testing.T) {
			c, err := project.Embedded(typ)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Buildable(); err != nil {
				t.Fatal(err)
			}
			if c.Template != "templates/"+typ {
				t.Errorf("template %q", c.Template)
			}
			if c.Project.CageImage != web.Project.CageImage || c.Project.ServeURL != web.Project.ServeURL {
				t.Errorf("cage %q at %q, the web kinds use %q at %q", c.Project.CageImage, c.Project.ServeURL, web.Project.CageImage, web.Project.ServeURL)
			}
			if c.Project.Delivery.Target != "cloudflare-workers" {
				t.Errorf("delivery %q", c.Project.Delivery.Target)
			}
			prod := c.NewProject("sketch")
			data, err := project.Marshal(prod)
			if err != nil {
				t.Fatal(err)
			}
			if _, problems := project.Parse(data, nil); len(problems) > 0 {
				t.Fatalf("the project profile is invalid: %v", problems)
			}
			cmds := prod.Commands
			for name, argv := range map[string][]string{"install": cmds.Install, "build": cmds.Build, "lint": cmds.Lint, "typecheck": cmds.Typecheck, "unit": cmds.Unit, "unit_files": cmds.UnitFiles, "mutate": cmds.Mutate, "e2e": cmds.E2E, "serve": cmds.Serve, "deploy_dry_run": cmds.DeployDryRun} {
				if len(argv) == 0 {
					t.Errorf("no %s command", name)
				}
			}
			tpl, err := c.TemplateFS()
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range []string{"package.json", "package-lock.json", "wrangler.jsonc", "index.html", ".gitignore", "playwright.config.ts", "e2e/features/home.feature", "e2e/steps/home.ts", "src/worker/index.ts", "src/client/main.tsx", "src/client/fonts.ts", "src/client/index.css", "test/worker/app.test.ts", "vitest.config.ts", "eslint.config.js"} {
				if _, err := fs.Stat(tpl, f); err != nil {
					t.Errorf("template lacks %s: %v", f, err)
				}
			}
			if _, err := fs.Stat(tpl, "node_modules"); err == nil {
				t.Error("the template must not carry node_modules")
			}
			if got := playwrightPin(tpl); got != want {
				t.Errorf("Playwright %q, but the cage image holds %q", got, want)
			}
			worker, err := fs.ReadFile(tpl, "src/worker/index.ts")
			if err != nil || !strings.Contains(string(worker), `"/healthz"`) {
				t.Errorf("the Worker must answer /healthz, which the serve step waits for: %v", err)
			}
			for _, d := range []string{"stack", "hosting", "toolchain", "fonts", "accessibility", "performance-html", "performance-weight", "browsers", "edge-cases"} {
				if _, ok := c.DefaultFor(d); !ok {
					t.Errorf("no %q default", d)
				}
			}
		})
	}
}

func TestTheThreeDTemplateShipsTheEngineItsCatalogueNames(t *testing.T) {
	c, err := project.Embedded("web-3d")
	if err != nil {
		t.Fatal(err)
	}
	tpl, err := c.TemplateFS()
	if err != nil {
		t.Fatal(err)
	}
	data, err := fs.ReadFile(tpl, "package.json")
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct {
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		t.Fatal(err)
	}
	for _, dep := range []string{"three", "@react-three/fiber", "@react-three/drei"} {
		if pkg.Dependencies[dep] == "" {
			t.Errorf("the Engineer has no network, so %s must be installed by the template", dep)
		}
	}
	stack, _ := c.DefaultFor("stack")
	if !strings.Contains(stack.Default, "three.js") || !strings.Contains(stack.Default, "react-three-fiber") {
		t.Errorf("stack default: %q", stack.Default)
	}
	for _, d := range []string{"frame-loop", "reduced-motion", "webgl-fallback", "capture", "frame-rate"} {
		if _, ok := c.DefaultFor(d); !ok {
			t.Errorf("no %q default", d)
		}
	}
}

func TestEveryChoosableKindSaysWhenItIsChosen(t *testing.T) {
	for _, typ := range project.ProjectTypes {
		c, err := project.Embedded(typ)
		if err != nil {
			t.Fatal(err)
		}
		if strings.TrimSpace(c.ChooseWhen) == "" {
			t.Errorf("%s has no choose_when: the Context creator could not tell when to pick it", typ)
		}
	}
	if !slices.Equal(project.ProjectTypes[len(project.ProjectTypes)-1:], []string{"freeform"}) {
		t.Errorf("freeform must be the last kind, the one tried when no other fits: %v", project.ProjectTypes)
	}
}
