package intake

import (
	"os"
	"path/filepath"
	"testing"
)

const asanaProductsProfile = `{"version": 3,
 "products": {"factory": {"paths": ["factory/**"]}, "chatbridge": {"paths": ["chatbridge/**"]}},
 "intake": {"adapter": "asana-tasks", "project": "P1", "tag": "factory"}}`

// withProducts is an Asana case whose intake reads a profile that declares the products
// factory and chatbridge.
func withProducts(t *testing.T) (*asanaCase, []string) {
	t.Helper()
	c := newAsana(t)
	config := filepath.Join(c.tmp, "project.json")
	if err := os.WriteFile(config, []byte(asanaProductsProfile), 0o644); err != nil {
		t.Fatal(err)
	}
	return c, []string{"--repo-config", config}
}

func TestTheProductOfAnAsanaTaskIsTheOneProductTagItCarries(t *testing.T) {
	t.Parallel()
	c, args := withProducts(t)
	c.forge.Tasks = []any{
		atask("111", map[string]any{"tags": tags("factory", "product:factory")}),
		atask("112", map[string]any{"tags": tags("product:chatbridge", "factory", "bug")}),
		atask("113", map[string]any{"tags": tags("factory", "Product:Factory")}),
	}
	c.ok(args...)
	equal(t, c.files(), []string{"as-111.json", "as-112.json", "as-113.json"}, "files")
	equal(t, c.task("as-111.json")["product"], "factory", "as-111 product")
	equal(t, c.task("as-112.json")["product"], "chatbridge", "as-112 product")
	equal(t, c.task("as-113.json")["product"], "factory", "a tag in another case")
}

func TestAnAsanaTaskWithNoUnknownOrTwoProductTagsIsSkippedWithTheReason(t *testing.T) {
	t.Parallel()
	c, args := withProducts(t)
	c.forge.Tasks = []any{
		atask("111", map[string]any{"tags": tags("factory")}),
		atask("112", map[string]any{"tags": tags("factory", "product:mobile")}),
		atask("113", map[string]any{"tags": tags("factory", "product:factory", "product:chatbridge")}),
		atask("114", map[string]any{"tags": tags("factory", "product:")}),
		atask("115", map[string]any{"tags": tags("factory", "product:factory")}),
	}
	res := c.ok(args...)
	equal(t, c.files(), []string{"as-115.json"}, "files")
	mustContain(t, res.stdout, "skipped as-111: the task has no product:<name> tag; the profile declares the products chatbridge, factory")
	mustContain(t, res.stdout, "skipped as-112: the tag product:mobile names no product the profile declares (chatbridge, factory)")
	mustContain(t, res.stdout, "skipped as-113: the task has 2 product tags (factory, chatbridge); it needs exactly one")
	mustContain(t, res.stdout, "skipped as-114: the tag product: names no product")
}

func TestASubTaskTakesItsProductFromItsOwnTags(t *testing.T) {
	t.Parallel()
	c, args := withProducts(t)
	parent := map[string]any{"gid": "111"}
	c.forge.Tasks = []any{atask("111", map[string]any{"tags": tags("factory", "product:factory")})}
	c.forge.Subtasks = map[string][]any{"111": {
		atask("201", map[string]any{"parent": parent, "tags": tags("factory", "product:chatbridge")}),
		atask("202", map[string]any{"parent": parent, "tags": tags("factory")})}}
	res := c.ok(args...)
	equal(t, c.files(), []string{"as-201.json"}, "files")
	equal(t, c.task("as-201.json")["product"], "chatbridge", "the sub-task's product, not its parent's")
	mustContain(t, res.stdout, "skipped as-202: the task has no product:<name> tag")
}

func TestAProfileWithoutProductsLeavesTheProductTagAloneAndWritesNoProduct(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	config := filepath.Join(c.tmp, "project.json")
	if err := os.WriteFile(config, []byte(`{"version": 3, "intake": {"adapter": "asana-tasks", "project": "P1", "tag": "factory"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c.forge.Tasks = []any{atask("111", map[string]any{"tags": tags("factory", "product:factory")}), atask("112", nil)}
	c.ok("--repo-config", config)
	equal(t, c.files(), []string{"as-111.json", "as-112.json"}, "files")
	for _, name := range c.files() {
		if _, has := c.task(name)["product"]; has {
			t.Errorf("%s names a product although the profile declares none", name)
		}
	}
}

func TestProductsThatAreNotAnObjectStopTheIntake(t *testing.T) {
	t.Parallel()
	c := newAsana(t)
	config := filepath.Join(c.tmp, "project.json")
	if err := os.WriteFile(config, []byte(`{"version": 3, "products": ["factory"], "intake": {"adapter": "asana-tasks", "project": "P1", "tag": "factory"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	c.forge.Tasks = []any{atask("111", nil)}
	res := c.intake("--repo-config", config)
	if res.code != 2 {
		t.Errorf("exit %d", res.code)
	}
	mustContain(t, res.stderr, "products is not an object")
	equal(t, c.forge.Requests(), nil, "requests")
}

func TestGitHubIntakeNeverWritesAProductEvenForAProfileWithProducts(t *testing.T) {
	t.Parallel()
	c := newGitHub(t)
	config := filepath.Join(c.tmp, "project.json")
	profile := `{"version": 3, "products": {"factory": {"paths": ["factory/**"]}}, "intake": {"adapter": "github-issues", "repo": "o/r", "label": "factory"}}`
	if err := os.WriteFile(config, []byte(profile), 0o644); err != nil {
		t.Fatal(err)
	}
	c.ok(list(goodIssue(4)), "--repo-config", config)
	equal(t, c.files(), []string{"gh-4.json"}, "files")
	if _, has := c.task("gh-4.json")["product"]; has {
		t.Error("a GitHub task names a product: prepare refuses it, as the profile says")
	}
}
