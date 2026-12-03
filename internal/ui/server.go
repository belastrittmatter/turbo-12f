package ui

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghissue"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/ghrepo"
	"github.com/huyle-gradion/turbo-12f/internal/board"
	"github.com/huyle-gradion/turbo-12f/internal/chatdb"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/feedbackdb"
	"github.com/huyle-gradion/turbo-12f/internal/metrics"
	"github.com/huyle-gradion/turbo-12f/internal/record"
	"github.com/huyle-gradion/turbo-12f/internal/setup"
	"github.com/huyle-gradion/turbo-12f/internal/store"
	"github.com/huyle-gradion/turbo-12f/internal/uistate"
)

//go:embed all:web/dist
var dist embed.FS

const (
	CookieName            = "t12_session"
	TailscaleOptOutCookie = "t12_ts_out"
	maxPasswordFails      = 10
	maxIPPasswordFails    = 30
	maxPasswordKeys       = 4096
	maxAuthBodyBytes      = 16 << 10
	passwordFailWindow    = 15 * time.Minute
)

const notBuilt = "The UI is not built: run factory/scripts/build-ui.sh"

type Server struct {
	Home                   record.Home
	Access                 access.Store
	BaseURL                string
	TrustTailscale         bool
	Mail                   func(to, subject, body string) error
	GitHub                 *GitHubOAuth
	PersonalGitHubViaHooks bool
	ConnVerifier           connections.Verifier
	Log                    io.Writer
	T12                    string
	ReadIssue              func(ref string) (ghissue.Issue, error)
	CheckGitHubAuth        func() (ghrepo.AuthStatus, error)
	ListGitHubIssues       func(repoSlug, state, query string, limit int) ([]ghissue.IssueSummary, error)
	ListWorkflowRuns       func(repoSlug string, limit int) ([]WorkflowRunSummary, error)
	ListGitHubRepos        func(query string, limit int) ([]ghrepo.Repo, error)
	GetGitHubRepo          func(ref string) (ghrepo.Repo, error)
	CloneOrSyncRepo        func(ref ghrepo.RepoRef, targetDir, defaultBranch string) error
	Observer               Observer
	Board                  *board.Service
	BoardSyncEvery         time.Duration
	boardLoop              boardLoop
	dbm                    dbMetering
	Metrics                *metrics.Store
	Setup                  *setup.Manager
	Cloud                  CloudBackend
	// Chat, when set, is the separate chat database: the transcript is mirrored there, and a message typed while the
	// factory database is down is kept there until the factory takes it. Nil keeps everything in the factory database.
	Chat *chatdb.Store
	// Feedback keeps what the Feedback button sends. Nil falls back to the factory database (Handler opens it).
	Feedback       *feedbackdb.Store
	chat           chatRuntime
	Environment    string
	StateBranch    string
	StreamInterval time.Duration
	NoSummaryStore bool
	BuildCommit    string
	BuildTime      string
	StartedAt      time.Time
	OnShutdown     func()
	AfterFunc      func(time.Duration, func()) func() bool
	jobs           jobs
	drain          drainGate
	signIns        sync.WaitGroup
	pwMu           sync.Mutex
	pwFails        map[string][]time.Time
	pwIPFails      map[string][]time.Time
	pwInFlight     map[string]int
	homeCache      homeCache
	cond           conditionalState
	waits          waitLimits
	gates          gateCache
	explain        explainState
	setupMu        sync.Mutex
	closeMu        sync.Mutex
	closed         chan struct{}
	isClosed       bool
}

func (s *Server) Idle() { s.signIns.Wait() }

func (s *Server) Handler() http.Handler {
	s.Home = s.Home.WithEventCache()
	s.startObserver()
	s.startBoardSync()
	s.startDBMeter()
	s.openFeedback()
	s.startChatDrain()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/session", s.session)
	mux.HandleFunc("POST /api/signin", s.signIn)
	mux.HandleFunc("POST /api/signin/password", s.signInPassword)
	mux.HandleFunc("POST /api/signin/tailscale", s.signInTailscale)
	mux.HandleFunc("GET /api/signin/github", s.githubStart)
	mux.HandleFunc("GET "+githubCallbackPath, s.githubCallback)
	mux.HandleFunc("POST /api/account/github/disconnect", s.signedIn(s.disconnectGitHub))
	mux.HandleFunc("POST /api/link", s.redeem)
	mux.HandleFunc("POST /api/signup", s.signUp)
	mux.HandleFunc("POST /api/signout", s.signedIn(s.signOut))
	mux.HandleFunc("POST /api/account/password", s.signedIn(s.changeOwnPassword))
	mux.HandleFunc("POST /api/account/tailscale", s.signedIn(s.linkOwnTailscale))
	mux.HandleFunc("GET /api/account/profile", s.signedIn(s.accountProfile))
	mux.HandleFunc("POST /api/account/profile", s.signedIn(s.saveAccountProfile))
	mux.HandleFunc("GET /api/account/learned", s.signedIn(s.accountLearned))
	mux.HandleFunc("POST /api/account/learned", s.signedIn(s.saveAccountLearned))
	mux.HandleFunc("POST /api/account/onboarding/skip", s.signedIn(s.skipOnboarding))
	mux.HandleFunc("POST /api/account/avatar", s.signedIn(s.setAccountAvatar))
	mux.HandleFunc("POST /api/feedback", s.signedIn(s.postFeedback))
	mux.HandleFunc("GET /api/feedback", s.signedIn(s.operator(s.feedbackPage)))
	mux.HandleFunc("POST /api/feedback/{id}/status", s.signedIn(s.operator(s.feedbackSetStatus)))
	mux.HandleFunc("GET /api/feedback/{id}/images/{n}", s.signedIn(s.feedbackImage))
	mux.HandleFunc("GET /api/account/handle-check", s.signedIn(s.handleCheckPage))
	mux.HandleFunc("GET /api/avatar/{sha}", s.signedIn(s.servePicture))
	mux.HandleFunc("GET /api/people", s.signedIn(s.peoplePage))
	mux.HandleFunc("GET /api/people/{handle}", s.signedIn(s.personPage))
	mux.HandleFunc("GET /api/people/{handle}/activity", s.signedIn(s.personActivityPage))
	mux.HandleFunc("POST /api/account/public-profile", s.signedIn(s.savePublicProfile))
	mux.HandleFunc("GET /api/t/{team}/activity", s.signedIn(s.teamActivityPage))
	mux.HandleFunc("POST /api/t/{team}/icon", s.signedIn(s.setTeamIcon))
	mux.HandleFunc("GET /api/account/settings", s.signedIn(s.accountSettingsPage))
	mux.HandleFunc("POST /api/account/general", s.signedIn(s.saveAccountGeneral))
	mux.HandleFunc("POST /api/account/sessions/revoke", s.signedIn(s.signOutOtherSessions))
	mux.HandleFunc("POST /api/account/delete", s.signedIn(s.deleteAccount))
	mux.HandleFunc("GET /api/home", s.signedIn(s.conditional(listPage, s.home)))
	mux.HandleFunc("POST /api/notifications/state", s.signedIn(s.updateNotificationState))
	mux.HandleFunc("GET /api/projects", s.signedIn(s.conditional(listPage, s.projectsPage)))
	mux.HandleFunc("POST /api/projects", s.signedIn(s.createProject))
	mux.HandleFunc("GET /api/access", s.signedIn(s.operator(s.accessPage)))
	mux.HandleFunc("POST /api/access/invite", s.signedIn(s.operator(s.invite)))
	mux.HandleFunc("POST /api/access/password", s.signedIn(s.operator(s.setUserPassword)))
	mux.HandleFunc("POST /api/access/tailscale", s.signedIn(s.operator(s.setUserTailscale)))
	mux.HandleFunc("POST /api/access/level", s.signedIn(s.operator(s.setLevel)))
	mux.HandleFunc("POST /api/access/operator", s.signedIn(s.operator(s.setOperator)))
	mux.HandleFunc("POST /api/access/transfer", s.signedIn(s.operator(s.transfer)))
	mux.HandleFunc("GET /api/agent", s.signedIn(s.agentPage))
	mux.HandleFunc("POST /api/agent", s.signedIn(s.operator(s.setAgent)))
	mux.HandleFunc("GET /api/mode", s.signedIn(s.conditional(modeSpec, s.modePage)))
	mux.HandleFunc("POST /api/mode", s.signedIn(s.operator(s.setMode)))
	mux.HandleFunc("GET /api/approvals", s.signedIn(s.conditional(approvalsSpec, s.approvalsPage)))
	mux.HandleFunc("POST /api/approvals/{id}", s.signedIn(s.decideApproval))
	mux.HandleFunc("GET /api/observer", s.signedIn(s.conditional(observerSpec, s.observerPage)))
	mux.HandleFunc("POST /api/observer", s.signedIn(s.operator(s.setObserver)))
	mux.HandleFunc("GET /api/github/repos", s.signedIn(s.githubRepos))
	mux.HandleFunc("GET /api/github/owners", s.signedIn(s.githubOwners))
	mux.HandleFunc("GET /api/github/issues", s.signedIn(s.githubIssues))
	mux.HandleFunc("GET /api/connections", s.signedIn(s.connectionsPage))
	mux.HandleFunc("POST /api/connections/{kind}", s.signedIn(s.connectionSave))
	mux.HandleFunc("POST /api/connections/{kind}/remove", s.signedIn(s.connectionRemove))
	mux.HandleFunc("POST /api/connections/{kind}/test", s.signedIn(s.connectionTest))
	mux.HandleFunc("GET /api/setup/status", s.signedIn(s.operator(s.setupStatus)))
	mux.HandleFunc("POST /api/setup/github/start", s.signedIn(s.operator(s.setupStart("github", (*setup.Manager).StartGitHubOAuth))))
	mux.HandleFunc("POST /api/setup/github/cancel", s.signedIn(s.operator(s.setupCancel("github", "GitHub"))))
	mux.HandleFunc("POST /api/setup/agy/oauth/start", s.signedIn(s.operator(s.setupStart("agy", (*setup.Manager).StartAgyOAuth))))
	mux.HandleFunc("POST /api/setup/agy/oauth/cancel", s.signedIn(s.operator(s.setupCancel("agy", "agy"))))
	mux.HandleFunc("POST /api/setup/agy/apikey", s.signedIn(s.operator(s.setupSaveAgyKey)))
	mux.HandleFunc("POST /api/setup/agy/mode", s.signedIn(s.operator(s.setupSetMode("Switched agy to Google OAuth mode.", (*setup.Manager).SetAgyMode))))
	mux.HandleFunc("POST /api/setup/omp/profile", s.signedIn(s.operator(s.setupSetOmpProfile)))
	mux.HandleFunc("POST /api/setup/omp/login/start", s.signedIn(s.operator(s.setupStart("omp", (*setup.Manager).StartOmpLogin))))
	mux.HandleFunc("POST /api/setup/omp/login/cancel", s.signedIn(s.operator(s.setupCancel("omp", "omp"))))
	mux.HandleFunc("POST /api/setup/test", s.signedIn(s.operator(s.setupTestProvider)))
	mux.HandleFunc("POST /api/conversations", s.signedIn(s.startRequest))
	mux.HandleFunc("POST /api/requests", s.signedIn(s.startRequest))
	s.registerConversationRoutes(mux, "/api/c/{id}")
	s.registerConversationRoutes(mux, "/api/r/{id}")
	mux.HandleFunc("GET /api/scorecard", s.signedIn(s.operator(s.scorecardPage)))
	mux.HandleFunc("GET /api/metrics/sloppiness", s.signedIn(s.sloppinessPage))
	mux.HandleFunc("GET /api/p/{project}/metrics", s.signedIn(s.teamOnly(s.projectMetricsPage)))
	mux.HandleFunc("GET /api/p/{project}", s.signedIn(s.projectRollupPage))
	mux.HandleFunc("POST /api/p/{project}/release", s.signedIn(s.projectReleaseAction))
	mux.HandleFunc("POST /api/p/{project}/archive", s.signedIn(s.projectAdmin(s.archiveProject)))
	mux.HandleFunc("POST /api/p/{project}/delete", s.signedIn(s.projectAdmin(s.deleteProject)))
	mux.HandleFunc("GET /api/p/{project}/access", s.signedIn(s.teamOnly(s.projectAccessPage)))
	mux.HandleFunc("POST /api/p/{project}/access/invite", s.signedIn(s.teamOnly(s.projectShareInvite)))
	mux.HandleFunc("POST /api/p/{project}/access/level", s.signedIn(s.teamOnly(s.projectSetLevel)))
	mux.HandleFunc("GET /api/p/{project}/preferences", s.signedIn(s.teamOnly(s.prefsPage)))
	mux.HandleFunc("POST /api/p/{project}/preferences", s.signedIn(s.teamOnly(s.setPref)))
	mux.HandleFunc("GET /api/p/{project}/deployments", s.signedIn(s.projectDeploymentsPage))
	mux.HandleFunc("GET /api/p/{project}/ci", s.signedIn(s.teamOnly(s.projectCIPage)))
	mux.HandleFunc("GET /api/p/{project}/logs", s.signedIn(s.teamOnly(s.projectLogsPage)))
	mux.HandleFunc("GET /api/p/{project}/env", s.signedIn(s.teamOnly(s.projectEnvPage)))
	mux.HandleFunc("POST /api/p/{project}/env", s.signedIn(s.teamOnly(s.projectEnvSet)))
	mux.HandleFunc("POST /api/p/{project}/env/delete", s.signedIn(s.teamOnly(s.projectEnvDelete)))
	mux.HandleFunc("GET /api/p/{project}/storage", s.signedIn(s.teamOnly(s.projectStoragePage)))
	mux.HandleFunc("POST /api/p/{project}/storage/cleanup", s.signedIn(s.teamOnly(s.projectStorageCleanup)))
	mux.HandleFunc("GET /api/p/{project}/usage", s.signedIn(s.teamOnly(s.projectUsagePage)))
	mux.HandleFunc("POST /api/p/{project}/preferences/decide", s.signedIn(s.teamOnly(s.decidePref)))
	mux.HandleFunc("GET /api/p/{project}/board", s.signedIn(s.boardPage))
	mux.HandleFunc("GET /api/p/{project}/board/issues/{issue}", s.signedIn(s.boardIssuePage))
	mux.HandleFunc("POST /api/p/{project}/board/issues", s.signedIn(s.boardCreate))
	mux.HandleFunc("POST /api/p/{project}/board/issues/{issue}", s.signedIn(s.boardUpdate))
	mux.HandleFunc("POST /api/p/{project}/board/issues/{issue}/comments", s.signedIn(s.boardComment))
	mux.HandleFunc("GET /api/p/{project}/board/issues/{issue}/images/{n}", s.signedIn(s.boardImage))
	mux.HandleFunc("POST /api/p/{project}/board/automations", s.signedIn(s.boardSetAutomation))
	mux.HandleFunc("POST /api/p/{project}/board/sync", s.signedIn(s.boardSync))
	mux.HandleFunc("POST /api/teams", s.signedIn(s.createTeam))
	mux.HandleFunc("GET /api/t/{team}", s.signedIn(s.teamDetailPage))
	mux.HandleFunc("POST /api/t/{team}", s.signedIn(s.updateTeam))
	mux.HandleFunc("POST /api/t/{team}/delete", s.signedIn(s.deleteTeam))
	mux.HandleFunc("POST /api/t/{team}/members/invite", s.signedIn(s.inviteTeamMember))
	mux.HandleFunc("POST /api/t/{team}/members/role", s.signedIn(s.setTeamMemberRole))
	mux.HandleFunc("POST /api/t/{team}/members/remove", s.signedIn(s.removeTeamMember))
	mux.HandleFunc("POST /api/t/{team}/invites/revoke", s.signedIn(s.revokeTeamInvite))
	mux.HandleFunc("POST /api/t/{team}/invites/respond", s.signedIn(s.respondTeamInvite))
	mux.HandleFunc("GET /api/t/{team}/request", s.signedIn(s.teamRequestPage))
	mux.HandleFunc("POST /api/t/{team}/request", s.signedIn(s.requestTeamAccess))
	mux.HandleFunc("POST /api/t/{team}/request/cancel", s.signedIn(s.cancelTeamRequest))
	mux.HandleFunc("POST /api/t/{team}/requests/approve", s.signedIn(s.approveTeamRequest))
	mux.HandleFunc("POST /api/t/{team}/requests/deny", s.signedIn(s.denyTeamRequest))
	mux.HandleFunc("POST /api/t/{team}/projects", s.signedIn(s.assignTeamProject))
	mux.HandleFunc("GET /", s.spa())
	return s.metered(s.headers(s.chatFailover(mux)))
}

func (s *Server) registerConversationRoutes(mux *http.ServeMux, prefix string) {
	mux.HandleFunc("GET "+prefix, s.signedIn(s.conditional(convPage, s.requestPage)))
	mux.HandleFunc("GET "+prefix+"/overview", s.signedIn(s.conditional(convPage, s.overviewPage)))
	mux.HandleFunc("GET "+prefix+"/graph", s.signedIn(s.conditional(convPage, s.graphPage)))
	mux.HandleFunc("GET "+prefix+"/stream", s.signedIn(s.graphStream))
	mux.HandleFunc("GET "+prefix+"/settings", s.signedIn(s.conditional(convPage, s.settingsPage)))
	mux.HandleFunc("GET "+prefix+"/conversation", s.signedIn(s.conditional(convPage, s.conversationPage)))
	mux.HandleFunc("GET "+prefix+"/decisions", s.signedIn(s.decisionsPage))
	mux.HandleFunc("GET "+prefix+"/questions", s.signedIn(s.conditional(convPage, s.questionsPage)))
	mux.HandleFunc("POST "+prefix+"/answer", s.signedIn(s.answer))
	mux.HandleFunc("POST "+prefix+"/issues", s.signedIn(s.updateRequestIssues))
	mux.HandleFunc("POST "+prefix+"/repo-name", s.signedIn(s.setRepoName))
	mux.HandleFunc("POST "+prefix+"/mock-ui/approve", s.signedIn(s.approveMockUI))
	s.registerMockUIRoutes(mux, prefix)
	mux.HandleFunc("POST "+prefix+"/github/sync", s.signedIn(s.syncGitHubBoard))
	mux.HandleFunc("POST "+prefix+"/confirm", s.signedIn(s.confirm))
	mux.HandleFunc("POST "+prefix+"/change", s.signedIn(s.change))
	mux.HandleFunc("GET "+prefix+"/report", s.signedIn(s.reportPage))
	mux.HandleFunc("GET "+prefix+"/acceptance", s.signedIn(s.acceptancePage))
	mux.HandleFunc("GET "+prefix+"/trace", s.signedIn(s.tracePage))
	mux.HandleFunc("GET "+prefix+"/quality", s.signedIn(s.qualityPage))
	mux.HandleFunc("GET "+prefix+"/timeline", s.signedIn(s.conditional(convPage, s.timelinePage)))
	mux.HandleFunc("GET "+prefix+"/release", s.signedIn(s.conditional(convPage, s.releasePage)))
	mux.HandleFunc("POST "+prefix+"/signoff", s.signedIn(s.releaseAction("signoff")))
	mux.HandleFunc("POST "+prefix+"/hold", s.signedIn(s.releaseAction("hold")))
	mux.HandleFunc("POST "+prefix+"/merge", s.signedIn(s.releaseAction("merge")))
	mux.HandleFunc("POST "+prefix+"/approve", s.signedIn(s.approveLane))
	mux.HandleFunc("GET "+prefix+"/evidence/{name}", s.signedIn(s.evidence))
	mux.HandleFunc("GET "+prefix+"/images/{name}", s.signedIn(s.requestImage))
	mux.HandleFunc("POST "+prefix+"/build", s.signedIn(s.build))
	mux.HandleFunc("POST "+prefix+"/explain", s.signedIn(s.explainBlocker))
	mux.HandleFunc("POST "+prefix+"/pause", s.signedIn(s.haltJob(true)))
	mux.HandleFunc("POST "+prefix+"/stop", s.signedIn(s.haltJob(false)))
	mux.HandleFunc("POST "+prefix+"/resume", s.signedIn(s.resume))
	mux.HandleFunc("POST "+prefix+"/preview", s.signedIn(s.preview))
	mux.HandleFunc("POST "+prefix+"/try", s.signedIn(s.tryPublish))
	mux.HandleFunc("GET "+prefix+"/bugbash", s.signedIn(s.bugbashPage))
	mux.HandleFunc("POST "+prefix+"/bugbash/mark", s.signedIn(s.bugbashAction("mark")))
	mux.HandleFunc("POST "+prefix+"/bugbash/report", s.signedIn(s.bugbashAction("report")))
	mux.HandleFunc("POST "+prefix+"/bugbash/invite", s.signedIn(s.inviteTester))
	mux.HandleFunc("POST "+prefix+"/rename", s.signedIn(s.renameRequest))
	mux.HandleFunc("POST "+prefix+"/pin", s.signedIn(s.pinRequest))
	mux.HandleFunc("POST "+prefix+"/archive", s.signedIn(s.archiveRequest))
	mux.HandleFunc("POST "+prefix+"/delete", s.signedIn(s.deleteRequest))
}

func (s *Server) spa() http.HandlerFunc {
	root, err := fs.Sub(dist, "web/dist")
	if err != nil {
		panic(err)
	}
	files := http.FileServerFS(root)
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			notFound(w)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if info, err := fs.Stat(root, name); err == nil && info.Mode().IsRegular() && name != "index.html" {
			if strings.HasPrefix(name, "assets/") {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "max-age=300")
			}
			files.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		index, err := fs.ReadFile(root, "index.html")
		if err != nil {
			http.Error(w, notBuilt, http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	}
}

func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' blob:; connect-src 'self'; form-action 'self'; frame-src 'self' https:; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		// Sign-in links carry their token in the URL: it must not leak to another site. Not no-referrer: under it
		// browsers send `Origin: null` on the app's own posts, which the same-origin check must refuse.
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store")
		if r.Method == http.MethodPost && !s.sameOrigin(r) {
			deny(w, http.StatusForbidden, "cross-site request refused")
			return
		}
		if r.Method == http.MethodPost {
			defer s.cond.writes.Add(1)
		}
		next.ServeHTTP(w, r)
	})
}

// sameOrigin is true when the POST names this app as its origin: browsers send Origin on every cross-site POST.
func (s *Server) sameOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	if base, err := url.Parse(s.BaseURL); err == nil && base.Host != "" && u.Scheme == base.Scheme && u.Host == base.Host {
		return true
	}
	return r.Host != "" && u.Host == r.Host && (!s.secure() || u.Scheme == "https")
}

func (s *Server) secure() bool { return strings.HasPrefix(s.BaseURL, "https://") }

func Local(baseURL string) bool {
	u, err := url.Parse(baseURL)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Hostname(), "localhost") {
		return true
	}
	ip := net.ParseIP(u.Hostname())
	return ip != nil && ip.IsLoopback()
}

// firstSignUp is true only on a factory run by hand on this machine: loopback address, no cloud backend. A hosted
// factory never makes a sign-up its Operator; its Operator comes from T12_OPERATOR_EMAIL or the shell.
func (s *Server) firstSignUp(r *http.Request) bool {
	return s.Cloud == nil && Local(s.BaseURL) && Local("http://"+r.Host)
}

func (s *Server) setCookie(w http.ResponseWriter, session string) {
	c := &http.Cookie{Name: CookieName, Value: session, Path: "/", HttpOnly: true, Secure: s.secure(), SameSite: http.SameSiteLaxMode}
	if session == "" {
		c.MaxAge = -1
	} else {
		c.Expires = time.Now().Add(access.SessionTTL)
	}
	http.SetCookie(w, c)
}

func (s *Server) setTailscaleOptOut(w http.ResponseWriter, out bool) {
	c := &http.Cookie{Name: TailscaleOptOutCookie, Value: "1", Path: "/", HttpOnly: true, Secure: s.secure(), SameSite: http.SameSiteLaxMode}
	if !out {
		c.Value = ""
		c.MaxAge = -1
	} else {
		c.Expires = time.Now().Add(access.SessionTTL)
	}
	http.SetCookie(w, c)
}

func clientIP(remoteAddr string) string {
	host, _, err := net.SplitHostPort(remoteAddr)
	if err != nil {
		host = remoteAddr
	}
	return strings.TrimSpace(host)
}

func isLoopbackRemote(remoteAddr string) bool {
	ip := net.ParseIP(clientIP(remoteAddr))
	return ip != nil && ip.IsLoopback()
}

func (s *Server) tailscaleLogin(r *http.Request) (string, bool) {
	if !s.TrustTailscale || !isLoopbackRemote(r.RemoteAddr) {
		return "", false
	}
	vals := r.Header.Values("Tailscale-User-Login")
	if len(vals) != 1 {
		return "", false
	}
	login := access.Normalize(vals[0])
	at := strings.IndexByte(login, '@')
	if at <= 0 || at >= len(login)-1 || strings.ContainsAny(login, " \t\r\n<>\"") {
		return "", false
	}
	return login, true
}

func pruneFails(m map[string][]time.Time, key string, cutoff time.Time) []time.Time {
	var kept []time.Time
	for _, t := range m[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(m, key)
		return nil
	}
	m[key] = kept
	return kept
}

func sweepExpiredFails(m map[string][]time.Time, cutoff time.Time) {
	for k := range m {
		pruneFails(m, k, cutoff)
	}
}

func trackableEmail(email string) bool {
	return email != "" && len(email) <= 254 && strings.Contains(email, "@")
}

func (s *Server) beginPasswordAttempt(email, ip string) bool {
	s.pwMu.Lock()
	defer s.pwMu.Unlock()
	if s.pwFails == nil {
		s.pwFails = map[string][]time.Time{}
	}
	if s.pwIPFails == nil {
		s.pwIPFails = map[string][]time.Time{}
	}
	if s.pwInFlight == nil {
		s.pwInFlight = map[string]int{}
	}
	cutoff := time.Now().Add(-passwordFailWindow)
	emailTracked := trackableEmail(email)
	if emailTracked {
		if len(pruneFails(s.pwFails, email, cutoff))+s.pwInFlight["e:"+email] >= maxPasswordFails {
			return false
		}
	}
	if ip != "" {
		if len(pruneFails(s.pwIPFails, ip, cutoff))+s.pwInFlight["i:"+ip] >= maxIPPasswordFails {
			return false
		}
	}
	if emailTracked {
		if _, ok := s.pwFails[email]; !ok && len(s.pwFails) >= maxPasswordKeys {
			sweepExpiredFails(s.pwFails, cutoff)
			if len(s.pwFails) >= maxPasswordKeys {
				return false
			}
		}
		s.pwInFlight["e:"+email]++
	}
	if ip != "" {
		if _, ok := s.pwIPFails[ip]; !ok && len(s.pwIPFails) >= maxPasswordKeys {
			sweepExpiredFails(s.pwIPFails, cutoff)
			if len(s.pwIPFails) >= maxPasswordKeys {
				if emailTracked {
					if n := s.pwInFlight["e:"+email] - 1; n <= 0 {
						delete(s.pwInFlight, "e:"+email)
					} else {
						s.pwInFlight["e:"+email] = n
					}
				}
				return false
			}
		}
		s.pwInFlight["i:"+ip]++
	}
	return true
}

func (s *Server) finishPasswordAttempt(email, ip string, failed bool) {
	s.pwMu.Lock()
	defer s.pwMu.Unlock()
	now := time.Now()
	if trackableEmail(email) {
		if n := s.pwInFlight["e:"+email] - 1; n <= 0 {
			delete(s.pwInFlight, "e:"+email)
		} else {
			s.pwInFlight["e:"+email] = n
		}
		if failed {
			if _, ok := s.pwFails[email]; ok || len(s.pwFails) < maxPasswordKeys {
				s.pwFails[email] = append(s.pwFails[email], now)
			}
		} else {
			delete(s.pwFails, email)
		}
	}
	if ip != "" {
		if n := s.pwInFlight["i:"+ip] - 1; n <= 0 {
			delete(s.pwInFlight, "i:"+ip)
		} else {
			s.pwInFlight["i:"+ip] = n
		}
		if failed {
			if _, ok := s.pwIPFails[ip]; ok || len(s.pwIPFails) < maxPasswordKeys {
				s.pwIPFails[ip] = append(s.pwIPFails[ip], now)
			}
		}
	}
}

func (s *Server) clearPasswordFails(email string) {
	s.pwMu.Lock()
	defer s.pwMu.Unlock()
	delete(s.pwFails, email)
}

type viewer struct {
	User    access.User
	Session string
	CSRF    string
}

type handler func(w http.ResponseWriter, r *http.Request, v viewer)

func (s *Server) signedIn(next handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil {
			deny(w, http.StatusUnauthorized, "sign in")
			return
		}
		u, ok, err := s.Access.User(c.Value)
		if err != nil {
			s.fail(w, err)
			return
		}
		if !ok {
			deny(w, http.StatusUnauthorized, "sign in")
			return
		}
		v := viewer{User: u, Session: c.Value, CSRF: csrf(c.Value)}
		if r.Method == http.MethodPost && subtle.ConstantTimeCompare([]byte(r.Header.Get("X-CSRF-Token")), []byte(v.CSRF)) != 1 {
			deny(w, http.StatusForbidden, "this page is out of date; reload it")
			return
		}
		next(w, r, v)
	}
}

func (s *Server) operator(next handler) handler {
	return func(w http.ResponseWriter, r *http.Request, v viewer) {
		if !v.User.Operator {
			if r.Method == http.MethodPost {
				deny(w, http.StatusForbidden, "only an Operator can do that")
			} else {
				notFound(w)
			}
			return
		}
		next(w, r, v)
	}
}

func csrf(session string) string { return store.SHA256([]byte("csrf:" + session))[:32] }

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		http.Error(w, "something went wrong", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

type fields map[string]any

func deny(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, fields{"error": msg})
}

func notFound(w http.ResponseWriter) { deny(w, http.StatusNotFound, "not found") }

func okJSON(w http.ResponseWriter, extra ...fields) {
	body := fields{"ok": true}
	for _, e := range extra {
		for k, v := range e {
			body[k] = v
		}
	}
	writeJSON(w, http.StatusOK, body)
}

func done(w http.ResponseWriter, err error) {
	if err != nil {
		deny(w, http.StatusConflict, err.Error())
		return
	}
	okJSON(w)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	ref := rand.Text()
	fmt.Fprintf(s.Log, "t12 ui: ref %s: %v\n", ref, err)
	status := http.StatusInternalServerError
	body := fields{"error": "the factory could not finish this request", "ref": ref}
	switch {
	case errors.Is(err, db.ErrQuota):
		status = http.StatusServiceUnavailable
		body["error"] = "The factory's database has reached its monthly plan quota. An Operator can raise it in Neon."
		body["detail"] = "Database quota exceeded."
	case errors.Is(err, record.ErrNoFile):
		body["detail"] = "A stored file referenced by this page is missing."
	case errors.Is(err, context.DeadlineExceeded):
		status = http.StatusGatewayTimeout
		body["detail"] = "The server did not finish the request before its deadline."
	case errors.Is(err, db.ErrTransient):
		status = http.StatusServiceUnavailable
		body["detail"] = "The database is temporarily unavailable."
	}
	writeJSON(w, status, body)
}

type signedInSession struct {
	SignedIn         bool          `json:"signedIn"`
	Mail             bool          `json:"mail"`
	Environment      string        `json:"environment,omitempty"`
	StateBranch      string        `json:"stateBranch,omitempty"`
	Email            string        `json:"email"`
	Operator         bool          `json:"operator"`
	HasPassword      bool          `json:"hasPassword"`
	NeedsOnboarding  bool          `json:"needsOnboarding,omitempty"`
	ProfileReady     bool          `json:"profileReady,omitempty"`
	DisplayName      string        `json:"displayName,omitempty"`
	Handle           string        `json:"handle,omitempty"`
	Avatar           string        `json:"avatar,omitempty"`
	Tailscale        string        `json:"tailscale,omitempty"`
	CurrentTailscale string        `json:"currentTailscale,omitempty"`
	CSRF             string        `json:"csrf"`
	Can              *capabilities `json:"can,omitempty"`
	Version          string        `json:"version,omitempty"`
}

type signedOutSession struct {
	SignedIn            bool   `json:"signedIn"`
	Mail                bool   `json:"mail"`
	Environment         string `json:"environment,omitempty"`
	StateBranch         string `json:"stateBranch,omitempty"`
	Bootstrap           bool   `json:"bootstrap,omitempty"`
	Tailscale           string `json:"tailscale,omitempty"`
	TailscaleAutoSignIn bool   `json:"tailscaleAutoSignIn,omitempty"`
	GitHub              bool   `json:"github,omitempty"`
	SignUp              bool   `json:"signUp,omitempty"`
}

func (s *Server) resolvedEnvironment() string {
	if env := strings.TrimSpace(s.Environment); env != "" {
		return env
	}
	if s.Cloud != nil {
		return "production"
	}
	return "local"
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	out := signedOutSession{
		Mail:        s.Mail != nil,
		Environment: s.resolvedEnvironment(),
		StateBranch: strings.TrimSpace(s.StateBranch),
		GitHub:      s.GitHub.enabled(),
		SignUp:      s.Mail != nil || s.firstSignUp(r),
	}
	if c, err := r.Cookie(CookieName); err == nil {
		u, ok, err := s.Access.User(c.Value)
		if err != nil {
			s.fail(w, err)
			return
		}
		if ok {
			res := signedInSession{
				SignedIn:        true,
				Mail:            s.Mail != nil,
				Environment:     s.resolvedEnvironment(),
				StateBranch:     strings.TrimSpace(s.StateBranch),
				Email:           u.Email,
				Operator:        u.Operator,
				HasPassword:     u.HasPassword(),
				NeedsOnboarding: u.NeedsOnboarding,
				Tailscale:       u.Tailscale,
				Handle:          u.Handle,
				Avatar:          u.Avatar,
				CSRF:            csrf(c.Value),
				Can:             s.withTeamRoles(s.capabilitiesPtr(u.Email), u),
				Version:         s.appVersion(),
			}
			if prof, ready, perr := s.readProfile("profile", u.Email); perr == nil {
				res.ProfileReady = ready
				if prof.DisplayName != "" {
					res.DisplayName = prof.DisplayName
				}
			}
			if tsLogin, hasTS := s.tailscaleLogin(r); hasTS && tsLogin != u.Email && tsLogin != u.Tailscale {
				res.CurrentTailscale = tsLogin
			}
			writeJSON(w, http.StatusOK, res)
			return
		}
	}
	if tsLogin, ok := s.tailscaleLogin(r); ok {
		out.SignUp = true
		out.Tailscale = tsLogin
		optedOut := false
		if c, err := r.Cookie(TailscaleOptOutCookie); err == nil && c.Value == "1" {
			optedOut = true
		}
		if !optedOut {
			can, err := s.Access.CanSignInTailscale(tsLogin)
			if err != nil {
				s.fail(w, err)
				return
			}
			if can {
				out.TailscaleAutoSignIn = true
			}
		}
	}
	if s.firstSignUp(r) {
		st, err := s.Access.Read()
		if err != nil {
			s.fail(w, err)
			return
		}
		if !st.HasOperator() {
			out.Bootstrap = true
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) signUp(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	tsLogin, _ := s.tailscaleLogin(r)
	email := access.Normalize(r.PostFormValue("email"))
	res, err := s.Access.SignUp(email, access.SignUpOptions{
		Password:      r.PostFormValue("password"),
		Tailscale:     tsLogin,
		FirstOperator: s.firstSignUp(r),
		Mail:          s.Mail != nil,
		Local:         s.firstSignUp(r) || tsLogin != "",
	})
	if err != nil {
		s.denyAccessErr(w, err, "")
		return
	}
	switch {
	case res.SessionID != "":
		s.setTailscaleOptOut(w, false)
		s.setCookie(w, res.SessionID)
		okJSON(w, fields{"signedIn": true})
		return
	case res.Link != "":
		s.signIns.Go(func() {
			s.send(email, "Confirm your email", "Open this link within 15 minutes to confirm your email and finish creating your account:\n\n"+s.linkURL(res.Link)+"\n")
		})
	case res.Existing:
		s.signIns.Go(func() { s.mailSignInLink(email) })
	}
	okJSON(w, fields{"signedIn": false, "verify": true})
}

func (s *Server) signIn(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	email := access.Normalize(r.PostFormValue("email"))
	s.signIns.Go(func() {
		s.mailSignInLink(email)
	})
	writeJSON(w, http.StatusOK, fields{"sent": true})
}

func (s *Server) signInPassword(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	email := access.Normalize(r.PostFormValue("email"))
	ip := clientIP(r.RemoteAddr)
	if !s.beginPasswordAttempt(email, ip) {
		deny(w, http.StatusTooManyRequests, "too many failed sign-in attempts; wait a few minutes and try again")
		return
	}
	id, _, err := s.Access.SignInPassword(email, r.PostFormValue("password"))
	if err != nil {
		if errors.Is(err, access.ErrCredentials) {
			s.finishPasswordAttempt(email, ip, true)
			deny(w, http.StatusUnauthorized, err.Error())
			return
		}
		s.finishPasswordAttempt(email, ip, false)
		s.fail(w, err)
		return
	}
	s.finishPasswordAttempt(email, ip, false)
	s.setTailscaleOptOut(w, false)
	s.setCookie(w, id)
	okJSON(w)
}

func (s *Server) signInTailscale(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	tsLogin, ok := s.tailscaleLogin(r)
	if !ok {
		deny(w, http.StatusForbidden, "Tailscale sign-in is not available on this connection")
		return
	}
	id, _, signedIn, err := s.Access.SignInTailscale(tsLogin)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !signedIn {
		deny(w, http.StatusForbidden, fmt.Sprintf("your Tailscale account (%s) has no factory access yet; ask for access or sign in with email and password", tsLogin))
		return
	}
	s.setTailscaleOptOut(w, false)
	s.setCookie(w, id)
	okJSON(w)
}

func (s *Server) mailSignInLink(email string) {
	link, ok, err := s.Access.SignInLink(email)
	if err != nil {
		fmt.Fprintf(s.Log, "t12 ui: sign-in link for %s: %v\n", email, err)
		return
	}
	if ok {
		s.send(email, "Your sign-in link", "Open this link within 15 minutes to sign in to the factory:\n\n"+s.linkURL(link)+"\n")
	}
}

func (s *Server) linkURL(t string) string {
	return strings.TrimRight(s.BaseURL, "/") + "/link?t=" + url.QueryEscape(t)
}

func (s *Server) send(to, subject, body string) {
	if s.Mail == nil {
		if s.Log != nil {
			fmt.Fprintf(s.Log, "t12 ui: no SMTP set up; give %s this link: %s", to, strings.TrimSpace(body[strings.LastIndex(body, "\n\n")+2:]))
			fmt.Fprintln(s.Log)
		}
		return
	}
	if err := s.Mail(to, subject, body); err != nil && s.Log != nil {
		fmt.Fprintf(s.Log, "t12 ui: mail to %s failed: %v\n", to, err)
	}
}

// The link page asks for a click before the link is used: mail scanners and link previews open links, and a link
// works once. That click is this POST.
func (s *Server) redeem(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	id, _, err := s.Access.Redeem(r.PostFormValue("t"), r.PostFormValue("email"), r.PostFormValue("password"))
	if err != nil {
		s.denyAccessErr(w, err, "")
		return
	}
	s.setTailscaleOptOut(w, false)
	s.setCookie(w, id)
	okJSON(w)
}

func (s *Server) signOut(w http.ResponseWriter, r *http.Request, v viewer) {
	if err := s.Access.SignOut(v.Session); err != nil {
		s.fail(w, err)
		return
	}
	s.forgetChatSession(v.Session)
	if s.TrustTailscale {
		s.setTailscaleOptOut(w, true)
	}
	s.setCookie(w, "")
	okJSON(w)
}

func (s *Server) changeOwnPassword(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	ip := clientIP(r.RemoteAddr)
	var err error
	if v.User.HasPassword() {
		if !s.beginPasswordAttempt(v.User.Email, ip) {
			deny(w, http.StatusTooManyRequests, "too many failed password attempts; wait a few minutes and try again")
			return
		}
		err = s.Access.ChangeOwnPassword(v.User, v.Session, r.PostFormValue("current"), r.PostFormValue("password"))
		s.finishPasswordAttempt(v.User.Email, ip, errors.Is(err, access.ErrCredentials))
	} else {
		err = s.Access.ChangeOwnPassword(v.User, v.Session, r.PostFormValue("current"), r.PostFormValue("password"))
	}
	if err != nil {
		if errors.Is(err, access.ErrCredentials) {
			deny(w, http.StatusBadRequest, "the current password is wrong")
			return
		}
		s.denyAccessErr(w, err, "")
		return
	}
	okJSON(w, fields{"notice": "Password saved."})
}

func (s *Server) linkOwnTailscale(w http.ResponseWriter, r *http.Request, v viewer) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	if r.PostFormValue("unlink") == "1" {
		if err := s.Access.UnlinkOwnTailscale(v.User); err != nil {
			s.denyAccessErr(w, err, "")
			return
		}
		if s.TrustTailscale {
			s.setTailscaleOptOut(w, true)
		}
		okJSON(w, fields{"tailscale": "", "notice": fmt.Sprintf("Unlinked Tailscale from %s.", v.User.Email)})
		return
	}
	tsLogin, ok := s.tailscaleLogin(r)
	if !ok {
		deny(w, http.StatusForbidden, "Tailscale sign-in is not available on this connection")
		return
	}
	if err := s.Access.LinkOwnTailscale(v.User, tsLogin); err != nil {
		s.denyAccessErr(w, err, "")
		return
	}
	s.setTailscaleOptOut(w, false)
	okJSON(w, fields{"tailscale": tsLogin, "notice": fmt.Sprintf("Linked Tailscale (%s) to %s.", tsLogin, v.User.Email)})
}

type requestRow struct {
	ID           string          `json:"id"`
	Title        string          `json:"title"`
	FullTitle    string          `json:"fullTitle"`
	Project      string          `json:"project"`
	DraftProject string          `json:"draftProject,omitempty"`
	DraftTeam    string          `json:"draftTeam,omitempty"`
	Repository   *repositoryView `json:"repository,omitempty"`
	Now          string          `json:"now"`
	Source       *sourceView     `json:"source,omitempty"`
	Sources      []sourceView    `json:"sources,omitempty"`

	State      string `json:"state"`
	TasksDone  int    `json:"tasksDone"`
	TasksTotal int    `json:"tasksTotal"`
	Updated    int64  `json:"updated"`
	Running    bool   `json:"running,omitempty"`
	Pinned     bool   `json:"pinned,omitempty"`
	WaitPaused bool   `json:"waitPaused,omitempty"`
}

type projectStat struct {
	Name       string `json:"name"`
	Repository string `json:"repository,omitempty"`
	Requests   int    `json:"requests"`
	Active     int    `json:"active"`
	Role       string `json:"role"`
	Healthy    bool   `json:"healthy"`
	Diagnostic string `json:"diagnostic,omitempty"`
}

func projectFSHealth(repoDir string) (bool, string) {
	if ok, diag := checkProjectRepoDir(repoDir, false); !ok {
		return false, diag
	}
	stamp, err := statProject(repoDir)
	if err != nil {
		return false, "Project configuration (.t12/config.json) is missing or invalid."
	}
	if !stamp.cacheable() {
		return false, "Project configuration (.t12/config.json) is missing or invalid."
	}
	return true, ""
}

type archivedProject struct {
	Name       string `json:"name"`
	Repository string `json:"repository,omitempty"`
	ArchivedAt string `json:"archivedAt,omitempty"`
	Requests   int    `json:"requests"`
}

type homePage struct {
	Requests         []requestRow       `json:"requests"`
	Projects         []string           `json:"projects"`
	ProjectRepos     map[string]string  `json:"projectRepos,omitempty"`
	ProjectTeams     map[string]string  `json:"projectTeams,omitempty"`
	ProjectMaxIssues map[string]int     `json:"projectMaxIssues,omitempty"`
	MaxIssues        int                `json:"maxIssues,omitempty"`
	Seen             []string           `json:"seen"`
	Teams            []teamSummaryView  `json:"teams,omitempty"`
	Inbox            []InboxItem        `json:"inbox"`
	Testing          []string           `json:"testing"`
	Notifications    []notificationItem `json:"notifications,omitempty"`
	ArchivedProjects []archivedProject  `json:"archivedProjects,omitempty"`
	ArchivedRequests []requestRow       `json:"archivedRequests,omitempty"`

	ProjectStats []projectStat `json:"projectStats"`
}

type homeInputs struct {
	st        access.State
	convs     []uistate.Conversation
	connected []record.ConnectedProject
	locked    func(record.RequestLock, string) bool
	notes     access.NotificationState
	gates     gateInputs
	saved     map[string]json.RawMessage
}

func (s *Server) readHomeInputs(email string) (homeInputs, error) {
	var in homeInputs
	var errs [3]error
	var wg sync.WaitGroup
	wg.Go(func() { in.st, errs[0] = s.Access.Read() })
	wg.Go(func() { in.convs, errs[1] = s.state().Conversations(s.ctx()) })
	wg.Go(func() { in.connected, errs[2] = s.Home.ConnectedProjects() })
	wg.Go(func() { in.locked = s.Home.RequestLockProbe() })
	wg.Go(func() {
		var err error
		if in.notes, err = s.Access.ReadNotifications(email); err != nil {
			in.notes = access.NotificationState{}
		}
	})
	wg.Go(func() { in.gates.ledger = s.ledgerStamp() })
	wg.Go(func() { in.saved = s.savedSummaries() })
	wg.Wait()
	in.gates.convs, in.gates.saved, in.gates.list = convsStamp(in.convs), in.saved, in.convs
	return in, errors.Join(errs[:]...)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request, v viewer) {
	in, err := s.readHomeInputs(v.User.Email)
	if err != nil {
		s.fail(w, err)
		return
	}
	st, connected, locked := in.st, in.connected, in.locked
	entries, err := s.entriesWith(in.convs, in.saved)
	if err != nil {
		s.fail(w, err)
		return
	}
	page := homePage{
		Requests:     []requestRow{},
		Projects:     []string{},
		MaxIssues:    s.maxIssues(""),
		Seen:         []string{},
		Testing:      []string{},
		ProjectStats: []projectStat{},
	}
	inv := s.buildProjectInventory(entries, connected)
	projects := inv.active
	projectRepos := inv.projectRepos
	archivedMap := inv.archived

	byID := make(map[string]*homeReqEntry, len(entries))
	inboxInputs := make([]inboxInput, 0, len(entries))
	legacyTeam := ""
	if teams := st.TeamsToBuildIn(v.User); len(teams) > 0 {
		legacyTeam = teams[0].Slug
	}
	for _, e := range entries {
		byID[e.id] = e
		project := inv.entryProject[e.id]
		if !st.CanSee(v.User, project, e.opener) {
			continue
		}
		if project == "" && e.meta.Team != "" && !st.CanSeeTeam(v.User, e.meta.Team) {
			continue
		}
		repoView := e.repository
		if repoView == nil && project != "" && projectRepos[project] != "" {
			repoView = repositoryFromSlug(projectRepos[project], "")
		}
		row := requestRow{
			ID:         e.id,
			Title:      e.title,
			FullTitle:  e.fullTitle,
			Project:    project,
			Repository: repoView,
			Now:        e.now,
			Source:     e.source,
			Sources:    e.sources,
			State:      e.state,
			TasksDone:  e.tasksDone,
			TasksTotal: e.tasksTotal,
			Updated:    e.updated,
		}
		if project == "" {
			row.DraftProject = e.draft
			row.DraftTeam = cmp.Or(e.meta.Team, legacyTeam)
		}
		meta := e.meta
		if meta.Title != "" {
			row.Title, row.FullTitle = meta.Title, meta.Title
		}
		row.Pinned = meta.Pinned
		if meta.Archived {
			page.ArchivedRequests = append(page.ArchivedRequests, row)
			continue
		}
		ctl := s.controlWith(e.id, locked)
		row.Running = !strings.HasPrefix(e.state, "done") && ctl.Job != ""
		active := ctl.halted
		if line := s.entryPause(project, e, false, active); line != "" {
			row.WaitPaused, row.Now = true, line
		}
		page.Requests = append(page.Requests, row)
		inboxInputs = append(inboxInputs, inboxInput{
			row:       row,
			opener:    e.opener,
			tasks:     e.tasks,
			boundRepo: e.boundRepo,
			delivered: e.delivered,
			active:    active,
		})
	}
	byNewest := func(a, b requestRow) int { return strings.Compare(b.ID, a.ID) }
	slices.SortFunc(page.Requests, func(a, b requestRow) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		return byNewest(a, b)
	})
	slices.SortFunc(page.ArchivedRequests, byNewest)
	slices.SortFunc(inboxInputs, func(a, b inboxInput) int { return strings.Compare(b.row.ID, a.row.ID) })
	page.Seen, page.Projects = visibleProjects(st, v.User, projects)
	visibleRepos := map[string]string{}
	visibleCaps := map[string]int{}
	for _, name := range page.Seen {
		repoSlug := projectRepos[name]
		if repoSlug != "" {
			visibleRepos[name] = repoSlug
		}
		if cap := s.maxIssues(projects[name]); cap > 0 && cap != page.MaxIssues {
			visibleCaps[name] = cap
		}
		healthy, diagnostic := projectFSHealth(projects[name])
		if s.Cloud != nil {
			var cpPtr *record.ConnectedProject
			if cp, ok := inv.connectedByName[name]; ok {
				cpPtr = &cp
			}
			healthy, diagnostic = s.cloudRequestHealth(cpPtr)
		}
		stat := projectStat{Name: name, Repository: repoSlug, Role: st.RoleIn(v.User, name), Healthy: healthy, Diagnostic: diagnostic}
		for _, row := range page.Requests {
			if row.Project == name {
				stat.Requests++
				if !strings.HasPrefix(row.State, "done") {
					stat.Active++
				}
			}
		}
		page.ProjectStats = append(page.ProjectStats, stat)
	}
	if len(archivedMap) > 0 {
		archNames := make([]string, 0, len(archivedMap))
		for name := range archivedMap {
			if st.CanManageProject(v.User, name) {
				archNames = append(archNames, name)
			}
		}
		slices.Sort(archNames)
		reqCounts := map[string]int{}
		for _, row := range page.Requests {
			if row.Project != "" {
				reqCounts[row.Project]++
			}
		}
		archivedList := make([]archivedProject, 0, len(archNames))
		for _, name := range archNames {
			cp := archivedMap[name]
			archivedList = append(archivedList, archivedProject{
				Name:       cp.Name,
				Repository: cp.Repository,
				ArchivedAt: cp.ArchivedAt,
				Requests:   reqCounts[cp.Name],
			})
		}
		if len(archivedList) > 0 {
			page.ArchivedProjects = archivedList
		}
	}
	if len(visibleRepos) > 0 {
		page.ProjectRepos = visibleRepos
	}
	if len(visibleCaps) > 0 {
		page.ProjectMaxIssues = visibleCaps
	}
	teams, prodTeams := s.teamSummariesForViewer(st, v, inv)
	if len(teams) > 0 {
		page.Teams = teams
	}
	if len(prodTeams) > 0 {
		page.ProjectTeams = prodTeams
	}
	var asleep map[string]bool
	page.Inbox, asleep = s.inboxSplit(st, v, inboxInputs, in.gates)
	page.Inbox = nonNil(page.Inbox)
	for i := range page.Requests {
		if row := &page.Requests[i]; asleep[row.ID] {
			row.WaitPaused, row.Now = true, s.staleLine(row.Project, row.Updated)
		}
	}
	for _, id := range st.TesterOf(v.User) {
		if e, ok := byID[id]; ok {
			if !e.delivered {
				page.Testing = append(page.Testing, id)
			}
			continue
		}
		ok, err := access.Tester(s.Home, st, v.User, id)
		if err != nil {
			fmt.Fprintf(s.Log, "t12 ui: testing %s for %s: %v\n", id, v.User.Email, err)
			continue
		}
		if ok {
			page.Testing = append(page.Testing, id)
		}
	}
	titleByID := make(map[string]string, len(page.Testing))
	for _, id := range page.Testing {
		if e := byID[id]; e != nil && e.title != "" {
			titleByID[id] = e.title
		}
	}
	page.Notifications = s.buildNotifications(in.notes, page.Inbox, page.Testing, titleByID, teamNotifications(st, v.User, in.notes))
	writeJSON(w, http.StatusOK, page)
}
