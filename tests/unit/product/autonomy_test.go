package product_test

import (
	"strings"
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/product"
)

func prefsWith(level, mode string, tokens, fixes int) product.Preferences {
	p := product.DefaultPreferences()
	p.Autonomy.Level, p.MergePolicy.Mode = level, mode
	p.Budgets.RetryTokensPerTask, p.Budgets.FixAttemptsPerLane = tokens, fixes
	return p
}

func TestAutonomyLevelsMoveOnlyTheLimitsAPersonCouldSetByHand(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		prefs product.Preferences
		want  product.Autonomy
	}{
		{"default is the explicit settings", prefsWith("default", "rules", 2, 3),
			product.Autonomy{Level: "default", FixAttempts: 3, RetryTokens: 2, MatchesWait: true}},
		{"an unset level is default", prefsWith("", "rules", 1, 2),
			product.Autonomy{Level: "default", FixAttempts: 2, RetryTokens: 1, MatchesWait: true}},
		{"an unknown level is default", prefsWith("yolo", "auto", 2, 3),
			product.Autonomy{Level: "default", FixAttempts: 3, RetryTokens: 2}},
		{"review makes every part wait even under merge mode auto", prefsWith("review", "auto", 2, 3),
			product.Autonomy{Level: "review", FixAttempts: 3, RetryTokens: 2, PartsWait: true, MatchesWait: true}},
		{"auto raises the budgets, retries and answers one question", prefsWith("auto", "rules", 2, 3),
			product.Autonomy{Level: "auto", FixAttempts: 4, RetryTokens: 3, StepRetries: 2, AnswerQuestions: 1, MatchesWait: true}},
		{"auto keeps a budget set higher by hand", prefsWith("auto", "rules", 5, 5),
			product.Autonomy{Level: "auto", FixAttempts: 5, RetryTokens: 5, StepRetries: 2, AnswerQuestions: 1, MatchesWait: true}},
		{"auto honours merge mode auto", prefsWith("auto", "auto", 2, 3),
			product.Autonomy{Level: "auto", FixAttempts: 4, RetryTokens: 3, StepRetries: 2, AnswerQuestions: 1}},
		{"turbo stops waiting at merge policy matches", prefsWith("turbo", "rules", 2, 3),
			product.Autonomy{Level: "turbo", FixAttempts: 5, RetryTokens: 5, StepRetries: 4, AnswerQuestions: 3}},
	} {
		if got := tc.prefs.ResolveAutonomy(""); got != tc.want {
			t.Errorf("%s: got %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestTheFactoryModeOverridesTheProductsLevelOnlyWhenItNamesALevel(t *testing.T) {
	t.Parallel()
	p := prefsWith("turbo", "rules", 2, 3)
	if got := p.ResolveAutonomy("review"); got.Level != "review" || !got.PartsWait || got.FixAttempts != 3 {
		t.Errorf("the factory mode review resolved to %+v", got)
	}
	for _, override := range []string{"", "yolo"} {
		if got := p.ResolveAutonomy(override); got.Level != "turbo" {
			t.Errorf("override %q replaced the product's turbo: %+v", override, got)
		}
	}
}

func TestAPreferencesFileWithoutAutonomyIsDefaultAndABadLevelIsRefused(t *testing.T) {
	t.Parallel()
	cfg := mustParse(t, validProduct, str(`{"schema": 1, "budgets": {"retry_tokens_per_task": 4}}`))
	if got := cfg.Preferences.ResolveAutonomy(""); got.Level != "default" || got.RetryTokens != 4 || got.StepRetries != 0 || got.AnswerQuestions != 0 {
		t.Errorf("a file that never heard of autonomy resolved to %+v", got)
	}
	cfg = mustParse(t, validProduct, str(`{"schema": 1, "autonomy": {"level": "turbo"}}`))
	if cfg.Preferences.ResolveAutonomy("").Level != "turbo" {
		t.Errorf("turbo was not read: %+v", cfg.Preferences.Autonomy)
	}
	_, problems := parse(t, validProduct, str(`{"schema": 1, "autonomy": {"level": "yolo"}}`))
	if !strings.Contains(strings.Join(problems, "\n"), "autonomy.level") {
		t.Errorf("a bad level gave %v, want a problem naming autonomy.level", problems)
	}
	var found product.Field
	fields, err := cfg.Fields()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fields {
		if f.Key == "autonomy.level" {
			found = f
		}
	}
	if !found.Safety || len(found.Enum) != 4 {
		t.Errorf("the level's field %+v: want a safety choice of the four levels", found)
	}
}

func TestTurboWaitsForADataLossMatchAndNothingElse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		level string
		rule  string
		want  bool
	}{
		{"turbo", "data-loss", true}, {"turbo", "auth", false}, {"turbo", "review", false},
		{"auto", "auth", true}, {"default", "licence", true},
	} {
		if got := prefsWith(tc.level, "rules", 2, 3).ResolveAutonomy("").Waits(tc.rule); got != tc.want {
			t.Errorf("%s, rule %s: waits %v, want %v", tc.level, tc.rule, got, tc.want)
		}
	}
	if prefsWith("auto", "auto", 2, 3).ResolveAutonomy("").Waits("data-loss") {
		t.Error("merge_policy.mode auto records a data-loss match without waiting, as it did before autonomy levels")
	}
}

func TestDiffCapWaiverWaitsBelowTurboOnly(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		level string
		mode  string
		want  bool
	}{
		{"review", "rules", true},
		{"review", "auto", true},
		{"default", "rules", true},
		{"default", "auto", true},
		{"auto", "rules", true},
		{"auto", "auto", true},
		{"turbo", "rules", false},
		{"turbo", "auto", false},
	} {
		if got := prefsWith(tc.level, tc.mode, 2, 3).ResolveAutonomy("").Waits("diff-cap-waiver"); got != tc.want {
			t.Errorf("level=%s mode=%s: Waits(diff-cap-waiver) = %v, want %v", tc.level, tc.mode, got, tc.want)
		}
	}
}
