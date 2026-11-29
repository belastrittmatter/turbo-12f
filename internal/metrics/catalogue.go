package metrics

// Direction says which way a metric is good.
const (
	Lower  = "lower"  // smaller is better
	Higher = "higher" // larger is better
)

// Def is the definition of one sloppiness metric. docs/metrics.md repeats it for people; a test keeps the two
// in step.
type Def struct {
	Scope      string
	Name       string
	Title      string
	Unit       string // count, ratio, seconds
	Good       string // Lower or Higher
	Limit      float64
	Definition string
	// Hidden metrics are recorded but not drawn: they are inputs to another metric.
	Hidden bool
}

// Breached says whether v is on the bad side of the limit. A value equal to the limit is not a breach, except
// for a limit of 0 on a "lower is better" count, which no value above it may exceed anyway.
func (d Def) Breached(v float64) bool {
	if d.Good == Higher {
		return v < d.Limit
	}
	return v > d.Limit
}

// Catalogue is every sloppiness metric, in display order.
var Catalogue = []Def{
	{ScopeUI, UIAxeSerious, "Serious accessibility issues", "count", Lower, 0,
		"Elements axe-core reports with critical or serious impact on the screens a lane captured, summed over viewports.", false},
	{ScopeUI, UIAxeViolations, "Accessibility issues", "count", Lower, 5,
		"Elements axe-core reports with any impact on the screens a lane captured, summed over viewports.", false},
	{ScopeUI, UIVisualDiffRatio, "Unplanned visual change", "ratio", Lower, 0.01,
		"Mean share of pixels that differ from the baseline on screens the plan did not say would change.", false},
	{ScopeUI, UIUnpredictedShots, "Unplanned screen changes", "count", Lower, 0,
		"Screenshots that differ from the baseline on a screen the plan did not name.", false},
	{ScopeUI, UIDesignViolations, "One-off styling", "count", Lower, 3,
		"Inline styles, hard-coded colours and arbitrary Tailwind values the change added to UI source.", false},
	{ScopeUI, UIUnstyledScreens, "Unstyled screens", "count", Lower, 0,
		"Captured screens that render with no stylesheet.", false},
	{ScopeUI, UIOverflowingScreen, "Sideways scrolling", "count", Lower, 0,
		"Captured screens wider than the viewport.", false},

	{ScopeCode, CodeMutationScore, "Mutation score", "ratio", Higher, 0.8,
		"Share of mutants of the changed lines that the tests kill, pooled over the conversation's lanes.", false},
	{ScopeCode, CodeSurvivingMutants, "Surviving mutants", "count", Lower, 3,
		"Mutants of the changed lines that no test caught.", false},
	{ScopeCode, CodeLintFindings, "Lint findings", "count", Lower, 3,
		"Times the lint step failed across the conversation's QC runs.", false},
	{ScopeCode, CodeReviewRounds, "Review change rounds", "count", Lower, 2,
		"Code reviews that asked for changes.", false},
	{ScopeCode, CodeRepairLoops, "Repair loops", "count", Lower, 3,
		"Times a lane was sent back to an earlier step to be fixed.", false},
	{ScopeCode, CodeFileChurn, "File churn", "ratio", Lower, 0.3,
		"Share of the files the conversation touched that another conversation of the project touched in the 7 days before.", false},
	{ScopeCode, CodeEscapedDefects, "Escaped defects", "count", Lower, 0,
		"Bugs people reported after the factory delivered.", false},
	{ScopeCode, CodeFilesTouched, "Files touched", "count", Lower, 0,
		"Distinct files the conversation's lanes changed; the input of file churn.", true},

	{ScopeQuestions, QuestionsAsked, "Questions asked", "count", Lower, 8,
		"Questions the factory asked the person, in all rounds and lanes.", false},
	{ScopeQuestions, QuestionsRounds, "Question rounds", "count", Lower, 3,
		"Times the factory stopped to wait for an answer.", false},
	{ScopeQuestions, QuestionsCustomRate, "Custom answers", "ratio", Lower, 0.4,
		"Share of questions that offered options and were answered in the person's own words instead.", false},
	{ScopeQuestions, QuestionsDefaultRate, "Defaults taken", "ratio", Lower, 0.5,
		"Share of questions answered with the factory's own suggestion, with \"Not sure\", or decided by the factory.", false},
	{ScopeQuestions, QuestionsReasked, "Re-asked topics", "count", Lower, 0,
		"Topics the factory asked about in more than one round.", false},
	{ScopeQuestions, QuestionsPlanChange, "Plan change requests", "ratio", Lower, 0.5,
		"Plan changes requested divided by plans shown.", false},
	{ScopeQuestions, QuestionsTimeToAccept, "Time to confirm", "seconds", Lower, 7200,
		"Seconds from the person's first message to confirming the plan.", false},
}

// Lookup finds a metric's definition.
func Lookup(name string) (Def, bool) {
	for _, d := range Catalogue {
		if d.Name == name {
			return d, true
		}
	}
	return Def{}, false
}
