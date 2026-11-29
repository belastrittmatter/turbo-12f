package project

import "slices"

const (
	AutonomyReview  = "review"
	AutonomyDefault = "default"
	AutonomyAuto    = "auto"
	AutonomyTurbo   = "turbo"
)

var AutonomyLevels = []string{AutonomyReview, AutonomyDefault, AutonomyAuto, AutonomyTurbo}

type AutonomyPrefs struct {
	Level string `json:"level"`
}

type Autonomy struct {
	Level           string
	FixAttempts     int
	RetryTokens     int
	StepRetries     int
	AnswerQuestions int
	PartsWait       bool
	MatchesWait     bool
}

func (a Autonomy) Waits(rule string) bool {
	if rule == diffCapWaiverRule {
		return a.Level != AutonomyTurbo
	}
	return a.MatchesWait || (a.Level == AutonomyTurbo && rule == dataLossRule)
}

const (
	dataLossRule      = "data-loss"
	diffCapWaiverRule = "diff-cap-waiver"
)

type autonomyLevel struct {
	fixAttempts, retryTokens, stepRetries, answers int
	partsWait, matchesWait                         bool
}

var autonomyLevels = map[string]autonomyLevel{
	AutonomyReview:  {partsWait: true, matchesWait: true},
	AutonomyDefault: {matchesWait: true},
	AutonomyAuto:    {fixAttempts: 4, retryTokens: 3, stepRetries: 2, answers: 1, matchesWait: true},
	AutonomyTurbo:   {fixAttempts: 5, retryTokens: 5, stepRetries: 4, answers: 3},
}

const AutonomyEnv = "T12_AUTONOMY"

func (p Preferences) ResolveAutonomy(override string) Autonomy {
	level := p.Autonomy.Level
	if slices.Contains(AutonomyLevels, override) {
		level = override
	}
	if !slices.Contains(AutonomyLevels, level) {
		level = AutonomyDefault
	}
	l := autonomyLevels[level]
	return Autonomy{
		Level:           level,
		FixAttempts:     max(p.Budgets.FixAttemptsPerLane, l.fixAttempts),
		RetryTokens:     max(p.Budgets.RetryTokensPerTask, l.retryTokens),
		StepRetries:     l.stepRetries,
		AnswerQuestions: l.answers,
		PartsWait:       l.partsWait,
		MatchesWait:     l.partsWait || (l.matchesWait && p.MergePolicy.Mode != "auto"),
	}
}
