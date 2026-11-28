package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/store"
)

const (
	maxDrainHold   = 5 * time.Minute
	maxUnixSockLen = 100
)

var chmodSocket = os.Chmod

func isPrivateDirOwnedBySelf(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Lstat(filepath.Clean(dir))
	if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Getuid()
}

type serverPhase int

const (
	phaseServing serverPhase = iota
	phaseDraining
	phaseClosing
	phaseClosed
)

func (p serverPhase) String() string {
	switch p {
	case phaseServing:
		return "serving"
	case phaseDraining:
		return "draining"
	case phaseClosing:
		return "closing"
	case phaseClosed:
		return "closed"
	default:
		return "unknown"
	}
}

type drainGate struct {
	phase     serverPhase
	gen       uint64
	release   func()
	stopTimer func() bool
}

func defaultAfterFunc(d time.Duration, f func()) func() bool {
	return time.AfterFunc(d, f).Stop
}

func (d *drainGate) stopTimerLocked() {
	if d.stopTimer != nil {
		d.stopTimer()
		d.stopTimer = nil
	}
	d.gen++
}

func (d *drainGate) armTimerLocked(afterFunc func(time.Duration, func()) func() bool, hold time.Duration, cancelFn func(uint64)) {
	d.stopTimerLocked()
	if hold > 0 {
		if afterFunc == nil {
			afterFunc = defaultAfterFunc
		}
		gen := d.gen
		d.stopTimer = afterFunc(hold, func() { cancelFn(gen) })
	}
}

func (d *drainGate) clearLocked(gen uint64) (func(), bool) {
	if d.phase != phaseDraining || d.gen != gen {
		return nil, false
	}
	d.phase = phaseServing
	d.stopTimerLocked()
	rel := d.release
	d.release = nil
	return rel, true
}

func (d *drainGate) enterLocked(afterFunc func(time.Duration, func()) func() bool, release func(), hold time.Duration, cancelFn func(uint64)) bool {
	d.release = release
	return d.renewLocked(afterFunc, hold, cancelFn)
}

func (d *drainGate) renewLocked(afterFunc func(time.Duration, func()) func() bool, hold time.Duration, cancelFn func(uint64)) bool {
	if hold == 0 {
		d.phase = phaseClosing
		d.stopTimerLocked()
		return true
	}
	d.phase = phaseDraining
	d.armTimerLocked(afterFunc, hold, cancelFn)
	return false
}

func (d *drainGate) beginClosingLocked() bool {
	if d.phase != phaseDraining {
		return false
	}
	d.phase = phaseClosing
	d.stopTimerLocked()
	return true
}

func (d *drainGate) closeLocked() func() {
	d.phase = phaseClosed
	d.stopTimerLocked()
	rel := d.release
	d.release = nil
	return rel
}

type ActiveJob struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
	Note string `json:"note,omitempty"`
	PID  int    `json:"pid,omitzero"`
}

type AdminStatus struct {
	Idle           bool        `json:"idle"`
	Phase          string      `json:"phase"`
	Commit         string      `json:"commit,omitempty"`
	BuildTime      string      `json:"buildTime,omitempty"`
	StartedAt      string      `json:"startedAt,omitempty"`
	PID            int         `json:"pid"`
	ObserverState  string      `json:"observerState,omitempty"`
	ActiveJobs     []ActiveJob `json:"activeJobs"`
	PreviewRunning bool        `json:"previewRunning"`
	ExternalBusy   bool        `json:"externalBusy"`
}

func AdminSocketPath(homeDir string) string {
	if p := strings.TrimSpace(os.Getenv("T12_ADMIN_SOCKET")); p != "" {
		return p
	}
	p := filepath.Join(homeDir, "admin.sock")
	if len(p) < maxUnixSockLen {
		return p
	}
	hash := store.SHA256([]byte(filepath.Clean(homeDir)))[:12]
	if xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR")); xdg != "" && filepath.IsAbs(xdg) && isPrivateDirOwnedBySelf(xdg) {
		cand := filepath.Join(xdg, "t12-"+hash+".sock")
		if len(cand) < maxUnixSockLen {
			return cand
		}
	}
	return filepath.Join("/tmp", fmt.Sprintf("t12-%d", os.Getuid()), hash+".sock")
}

func (s *Server) collectJobsLocked() ([]ActiveJob, bool) {
	active := []ActiveJob{}
	previewRunning := false
	for id, jb := range s.jobs.byID {
		if !jb.running {
			continue
		}
		if id == previewKey {
			previewRunning = true
			continue
		}
		active = append(active, ActiveJob{ID: id, Kind: jb.kind, Note: jb.note, PID: jb.pid})
	}
	slices.SortFunc(active, func(a, b ActiveJob) int { return cmp.Compare(a.ID, b.ID) })
	return active, previewRunning
}

func (s *Server) buildStatus(phase serverPhase, active []ActiveJob, previewRunning, externalBusy bool, obsState string, obsActive, waitPreview bool) AdminStatus {
	started := ""
	if !s.StartedAt.IsZero() {
		started = s.StartedAt.UTC().Format(time.RFC3339)
	}
	idle := (phase == phaseServing || phase == phaseDraining) &&
		len(active) == 0 && (!waitPreview || !previewRunning) && !obsActive && !externalBusy
	return AdminStatus{
		Idle:           idle,
		Phase:          phase.String(),
		Commit:         s.BuildCommit,
		BuildTime:      s.BuildTime,
		StartedAt:      started,
		PID:            os.Getpid(),
		ObserverState:  obsState,
		ActiveJobs:     active,
		PreviewRunning: previewRunning,
		ExternalBusy:   externalBusy,
	}
}

func (s *Server) observerInfo() (string, bool) {
	loop := s.observerLoop()
	if loop == nil {
		return "", false
	}
	st, _ := loop.Status()
	return string(st), loop.Active()
}

func (s *Server) probeExternalLocked(serving bool) (bool, error) {
	if !serving || s.Home.Dir == "" {
		return false, nil
	}
	rel, busy, err := s.Home.TryExclusiveActivity()
	if err != nil {
		return true, err
	}
	if busy {
		return true, nil
	}
	if rel != nil {
		rel()
	}
	return false, nil
}

func (s *Server) AdminStatus(waitPreview bool) AdminStatus {
	obsState, obsActive := s.observerInfo()
	s.jobs.mu.Lock()
	active, previewRunning := s.collectJobsLocked()
	phase := s.drain.phase
	externalBusy, err := s.probeExternalLocked(phase == phaseServing)
	s.jobs.mu.Unlock()
	if err != nil && s.Log != nil {
		fmt.Fprintf(s.Log, "t12 ui: active.lock check failed: %v\n", err)
	}
	return s.buildStatus(phase, active, previewRunning, externalBusy, obsState, obsActive, waitPreview)
}

var (
	errInvalidHold   = errors.New("invalid hold duration")
	errServerClosing = errors.New("server is closing")
	errNeedDrain     = errors.New("drain the server first")
)

type drainOutcome struct {
	phase           serverPhase
	active          []ActiveJob
	previewRunning  bool
	externalBusy    bool
	drained         bool
	triggerShutdown bool
	obsRetry        bool
	err             error
}

func (s *Server) tryDrainLocked(waitPreview bool, hold time.Duration) drainOutcome {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	active, previewRunning := s.collectJobsLocked()
	phase := s.drain.phase
	out := drainOutcome{phase: phase, active: active, previewRunning: previewRunning}
	if phase == phaseClosing || phase == phaseClosed {
		out.err = errServerClosing
		return out
	}
	if phase == phaseDraining {
		if waitPreview && previewRunning {
			return out
		}
		out.triggerShutdown = s.drain.renewLocked(s.AfterFunc, hold, s.cancelDrain)
		out.phase = s.drain.phase
		out.drained = true
		return out
	}
	if len(active) > 0 || (waitPreview && previewRunning) {
		return out
	}
	loop := s.observerLoop()
	if loop != nil && !loop.TryDrain() {
		out.obsRetry = true
		return out
	}
	var release func()
	if s.Home.Dir != "" {
		rel, busy, err := s.Home.TryExclusiveActivity()
		if err != nil || busy {
			if loop != nil {
				loop.CancelDrain()
			}
			out.externalBusy = true
			out.err = err
			return out
		}
		release = rel
	}
	out.triggerShutdown = s.drain.enterLocked(s.AfterFunc, release, hold, s.cancelDrain)
	out.phase = s.drain.phase
	out.drained = true
	return out
}

func (s *Server) tryDrain(waitPreview bool, hold time.Duration) (AdminStatus, bool, bool, error) {
	if hold < 0 || hold > maxDrainHold {
		return AdminStatus{}, false, false, errInvalidHold
	}
	if hold == 0 && s.OnShutdown == nil {
		return AdminStatus{}, false, false, errors.New("hold=0 requires OnShutdown")
	}
	res := s.tryDrainLocked(waitPreview, hold)
	obsState, obsActive := s.observerInfo()
	if res.obsRetry {
		obsActive = true
	}
	return s.buildStatus(res.phase, res.active, res.previewRunning, res.externalBusy, obsState, obsActive, waitPreview), res.drained, res.triggerShutdown, res.err
}

func (s *Server) TryDrain(waitPreview bool, hold time.Duration) (AdminStatus, bool, error) {
	st, drained, triggerShutdown, err := s.tryDrain(waitPreview, hold)
	if triggerShutdown && s.OnShutdown != nil {
		go s.OnShutdown()
	}
	return st, drained, err
}

func (s *Server) cancelDrain(gen uint64) {
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	release, ok := s.drain.clearLocked(gen)
	if !ok {
		return
	}
	if loop := s.observerLoop(); loop != nil {
		loop.CancelDrain()
	}
	if release != nil {
		release()
	}
}

func (s *Server) beginShutdown() error {
	if s.OnShutdown == nil {
		return errors.New("shutdown requires OnShutdown")
	}
	s.jobs.mu.Lock()
	defer s.jobs.mu.Unlock()
	if !s.drain.beginClosingLocked() {
		return errNeedDrain
	}
	return nil
}

func (s *Server) AdminHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /status", func(w http.ResponseWriter, r *http.Request) {
		waitPreview := r.URL.Query().Get("wait_preview") == "1"
		writeJSON(w, http.StatusOK, s.AdminStatus(waitPreview))
	})
	mux.HandleFunc("POST /drain", func(w http.ResponseWriter, r *http.Request) {
		waitPreview := r.URL.Query().Get("wait_preview") == "1"
		var hold time.Duration
		if raw := strings.TrimSpace(r.URL.Query().Get("hold")); raw != "" {
			d, err := time.ParseDuration(raw)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, fields{"error": "invalid hold duration"})
				return
			}
			hold = d
		}
		st, drained, triggerShutdown, err := s.tryDrain(waitPreview, hold)
		if err != nil {
			code := http.StatusInternalServerError
			if errors.Is(err, errInvalidHold) {
				code = http.StatusBadRequest
			} else if errors.Is(err, errServerClosing) {
				code = http.StatusServiceUnavailable
			}
			writeJSON(w, code, fields{"error": err.Error()})
			return
		}
		if !drained {
			writeJSON(w, http.StatusConflict, st)
			return
		}
		writeJSON(w, http.StatusOK, st)
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		if triggerShutdown && s.OnShutdown != nil {
			go s.OnShutdown()
		}
	})
	mux.HandleFunc("POST /shutdown", func(w http.ResponseWriter, r *http.Request) {
		if err := s.beginShutdown(); err != nil {
			code := http.StatusInternalServerError
			if errors.Is(err, errNeedDrain) {
				code = http.StatusConflict
			}
			writeJSON(w, code, fields{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, fields{"ok": true, "pid": os.Getpid()})
		if fl, ok := w.(http.Flusher); ok {
			fl.Flush()
		}
		if s.OnShutdown != nil {
			go s.OnShutdown()
		}
	})
	return mux
}

func isDirUnder(path, root string) bool {
	if root == "" {
		return false
	}
	cleanPath := filepath.Clean(path)
	cleanRoot := filepath.Clean(root)
	if resolved, err := filepath.EvalSymlinks(cleanRoot); err == nil && resolved != "" {
		if cleanPath == resolved || strings.HasPrefix(cleanPath, resolved+string(filepath.Separator)) {
			return true
		}
	}
	return cleanPath == cleanRoot || strings.HasPrefix(cleanPath, cleanRoot+string(filepath.Separator))
}

func ensureAdminSocketDir(sockPath string) error {
	absDir, err := filepath.Abs(filepath.Dir(sockPath))
	if err != nil {
		return err
	}
	info, err := os.Lstat(absDir)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(absDir, 0o700); err != nil {
			return err
		}
		info, err = os.Lstat(absDir)
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("admin socket parent %s must be a directory", absDir)
	}
	if isDirUnder(absDir, "/tmp") || isDirUnder(absDir, os.TempDir()) || info.Mode().Perm()&0o002 != 0 {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || int(stat.Uid) != os.Getuid() || info.Mode().Perm()&0o022 != 0 {
			return fmt.Errorf("admin socket parent %s must be owned by uid %d and not group/world-writable", absDir, os.Getuid())
		}
	}
	return nil
}

func (s *Server) StartAdmin(sockPath string) (func(), error) {
	if len(sockPath) >= maxUnixSockLen {
		return nil, fmt.Errorf("admin socket path %q is %d bytes (limit %d); pass --admin-socket or set T12_ADMIN_SOCKET to a shorter path", sockPath, len(sockPath), maxUnixSockLen-1)
	}
	if err := ensureAdminSocketDir(sockPath); err != nil {
		return nil, err
	}
	if info, err := os.Lstat(sockPath); err == nil {
		if info.Mode()&os.ModeSocket == 0 {
			return nil, fmt.Errorf("admin socket path %s exists and is not a socket", sockPath)
		}
		conn, dialErr := net.DialTimeout("unix", sockPath, 200*time.Millisecond)
		if dialErr == nil {
			_ = conn.Close()
			return nil, fmt.Errorf("admin socket %s is already active", sockPath)
		}
		if err := os.Remove(sockPath); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	ln, err := net.Listen("unix", sockPath)
	if err != nil {
		return nil, err
	}
	if ul, ok := ln.(*net.UnixListener); ok {
		ul.SetUnlinkOnClose(false)
	}
	if err := chmodSocket(sockPath, 0o600); err != nil {
		if (!errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP)) || !isPrivateDirOwnedBySelf(filepath.Dir(sockPath)) {
			_ = ln.Close()
			_ = os.Remove(sockPath)
			return nil, err
		}
	}
	sockInfo, _ := os.Stat(sockPath)
	srv := &http.Server{
		Handler:           s.AdminHandler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && s.Log != nil {
			fmt.Fprintf(s.Log, "t12 ui: admin socket: %v\n", err)
		}
	}()
	return sync.OnceFunc(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		if sockInfo != nil {
			if curInfo, err := os.Stat(sockPath); err == nil && os.SameFile(sockInfo, curInfo) {
				_ = os.Remove(sockPath)
			}
		}
	}), nil
}
