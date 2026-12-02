package ui

import (
	"reflect"

	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/setup"
)

type ContractBinding struct {
	Route  string
	TSType string
	Types  []reflect.Type
}

func ContractTypes() []ContractBinding {
	return []ContractBinding{
		{Route: "GET /api/session", TSType: "Session", Types: []reflect.Type{reflect.TypeFor[signedOutSession](), reflect.TypeFor[signedInSession]()}},
		{Route: "GET /api/account/profile", TSType: "ProfileResponse", Types: []reflect.Type{reflect.TypeFor[profileResponse]()}},
		{Route: "GET /api/account/learned", TSType: "LearnedPage", Types: []reflect.Type{reflect.TypeFor[learnedPage]()}},
		{Route: "GET /api/account/settings", TSType: "AccountSettingsPage", Types: []reflect.Type{reflect.TypeFor[accountSettingsPage]()}},
		{Route: "GET /api/home", TSType: "Home", Types: []reflect.Type{reflect.TypeFor[homePage]()}},
		{Route: "GET /api/projects", TSType: "ProjectsPage", Types: []reflect.Type{reflect.TypeFor[projectsView]()}},
		{Route: "GET /api/access", TSType: "AccessPage", Types: []reflect.Type{reflect.TypeFor[accessPage]()}},
		{Route: "GET /api/agent", TSType: "Agent", Types: []reflect.Type{reflect.TypeFor[agentPage]()}},
		{Route: "GET /api/mode", TSType: "ModePage", Types: []reflect.Type{reflect.TypeFor[modePage]()}},
		{Route: "GET /api/approvals", TSType: "ApprovalsPage", Types: []reflect.Type{reflect.TypeFor[approvalsPage]()}},
		{Route: "GET /api/observer", TSType: "ObserverPage", Types: []reflect.Type{reflect.TypeFor[observerView]()}},
		{Route: "GET /api/github/repos", TSType: "GitHubReposResponse", Types: []reflect.Type{reflect.TypeFor[githubReposResponse]()}},
		{Route: "GET /api/github/owners", TSType: "GitHubOwnersResponse", Types: []reflect.Type{reflect.TypeFor[githubOwnersResponse]()}},
		{Route: "GET /api/github/issues", TSType: "GitHubIssuesResponse", Types: []reflect.Type{reflect.TypeFor[githubIssuesResponse]()}},
		{Route: "GET /api/connections", TSType: "ConnectionsPage", Types: []reflect.Type{reflect.TypeFor[connectionsPage]()}},
		{Route: "GET /api/setup/status", TSType: "SetupStatus", Types: []reflect.Type{reflect.TypeFor[setup.StatusResponse]()}},
		{Route: "GET /api/r/{id}", TSType: "ProgressPage", Types: []reflect.Type{reflect.TypeFor[progressPage]()}},
		{Route: "GET /api/r/{id}/overview", TSType: "OverviewPage", Types: []reflect.Type{reflect.TypeFor[overviewPage]()}},
		{Route: "GET /api/r/{id}/graph", TSType: "FlowGraphPage", Types: []reflect.Type{reflect.TypeFor[flowGraphPage]()}},
		{Route: "GET /api/r/{id}/settings", TSType: "SettingsPage", Types: []reflect.Type{reflect.TypeFor[settingsPage]()}},
		{Route: "GET /api/r/{id}/conversation", TSType: "ConversationPage", Types: []reflect.Type{reflect.TypeFor[conversationPage]()}},
		{Route: "GET /api/r/{id}/decisions", TSType: "DecisionsPage", Types: []reflect.Type{reflect.TypeFor[decisionsPage]()}},
		{Route: "GET /api/r/{id}/questions", TSType: "QuestionsPage", Types: []reflect.Type{reflect.TypeFor[questionsPage]()}},
		{Route: "GET /api/r/{id}/report", TSType: "ReportPage", Types: []reflect.Type{reflect.TypeFor[reportPage]()}},
		{Route: "GET /api/r/{id}/acceptance", TSType: "AcceptancePage", Types: []reflect.Type{reflect.TypeFor[acceptancePage]()}},
		{Route: "GET /api/r/{id}/trace", TSType: "TracePage", Types: []reflect.Type{reflect.TypeFor[tracePage]()}},
		{Route: "GET /api/r/{id}/quality", TSType: "QualityPage", Types: []reflect.Type{reflect.TypeFor[qualityPage]()}},
		{Route: "GET /api/r/{id}/timeline", TSType: "TimelinePage", Types: []reflect.Type{reflect.TypeFor[metrics.TimelinePage]()}},
		{Route: "GET /api/r/{id}/release", TSType: "ReleasePage", Types: []reflect.Type{reflect.TypeFor[releasePage]()}},
		{Route: "GET /api/r/{id}/bugbash", TSType: "BugbashPage", Types: []reflect.Type{reflect.TypeFor[bugbashPage]()}},
		{Route: "GET /api/scorecard", TSType: "ScorecardPage", Types: []reflect.Type{reflect.TypeFor[scorecardPage]()}},
		{Route: "GET /api/metrics/sloppiness", TSType: "SloppinessPage", Types: []reflect.Type{reflect.TypeFor[metrics.SloppinessPage]()}},
		{Route: "GET /api/p/{project}/metrics", TSType: "ProjectMetricsPage", Types: []reflect.Type{reflect.TypeFor[metrics.ProjectMetricsPage]()}},
		{Route: "GET /api/p/{project}", TSType: "ProjectPage", Types: []reflect.Type{reflect.TypeFor[projectPage]()}},
		{Route: "GET /api/p/{project}/access", TSType: "ProjectAccessPage", Types: []reflect.Type{reflect.TypeFor[projectAccessPage]()}},
		{Route: "GET /api/p/{project}/preferences", TSType: "PrefsPage", Types: []reflect.Type{reflect.TypeFor[prefsPage]()}},
		{Route: "GET /api/p/{project}/deployments", TSType: "DeploymentsPage", Types: []reflect.Type{reflect.TypeFor[projectDeploymentsPage]()}},
		{Route: "GET /api/p/{project}/ci", TSType: "CIPage", Types: []reflect.Type{reflect.TypeFor[projectCIPage]()}},
		{Route: "GET /api/p/{project}/logs", TSType: "LogsPage", Types: []reflect.Type{reflect.TypeFor[projectLogsPage]()}},
		{Route: "GET /api/p/{project}/env", TSType: "EnvPage", Types: []reflect.Type{reflect.TypeFor[projectEnvPage]()}},
		{Route: "GET /api/p/{project}/storage", TSType: "StoragePage", Types: []reflect.Type{reflect.TypeFor[projectStoragePage]()}},
		{Route: "GET /api/p/{project}/usage", TSType: "ScorecardPage", Types: []reflect.Type{reflect.TypeFor[scorecardPage]()}},
		{Route: "GET /api/p/{project}/board", TSType: "BoardPage", Types: []reflect.Type{reflect.TypeFor[boardPage]()}},
		{Route: "GET /api/p/{project}/board/issues/{issue}", TSType: "BoardIssuePage", Types: []reflect.Type{reflect.TypeFor[boardIssuePage]()}},
		{Route: "GET /api/t/{team}", TSType: "TeamPage", Types: []reflect.Type{reflect.TypeFor[teamDetailPage]()}},
		{Route: "GET /api/people", TSType: "PeoplePage", Types: []reflect.Type{reflect.TypeFor[peoplePage]()}},
		{Route: "GET /api/people/{handle}", TSType: "PersonProfile", Types: []reflect.Type{reflect.TypeFor[personProfile]()}},
		{Route: "GET /api/people/{handle}/activity", TSType: "ActivityPage", Types: []reflect.Type{reflect.TypeFor[activityPage]()}},
		{Route: "GET /api/t/{team}/activity", TSType: "ActivityPage", Types: []reflect.Type{reflect.TypeFor[activityPage]()}},
		{Route: "GET /api/account/handle-check", TSType: "HandleCheck", Types: []reflect.Type{reflect.TypeFor[handleCheck]()}},
		{Route: "GET /api/t/{team}/request", TSType: "TeamAskPage", Types: []reflect.Type{reflect.TypeFor[teamAskPage]()}},
		{Route: "GET /api/feedback", TSType: "FeedbackPage", Types: []reflect.Type{reflect.TypeFor[feedbackListPage]()}},
	}
}
