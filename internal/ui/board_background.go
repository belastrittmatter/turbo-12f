package ui

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/board"
)

// boardSyncEvery is how often a self-hosted server syncs every project's board with GitHub.
const boardSyncEvery = 2 * time.Minute

// boardSystemUser is who the board's unattended work acts as. The automations a project's Editors switched on run
// without a person at the page, with the factory's own authority; the audit log names this actor.
const boardSystemUser = "board-automation"

type boardLoop struct {
	once sync.Once
	shut sync.Once
	stop chan struct{}
	done sync.WaitGroup
}

// boardBase is the board service of this server, or nil when it has no database.
func (s *Server) boardBase() *board.Service {
	if s.Board != nil {
		return s.Board
	}
	if s.Home.DB != nil {
		return board.NewService(s.Home.DB, board.NewHTTPGitHub())
	}
	return nil
}

func (s *Server) boardSystem() (*board.Service, board.Actor) {
	base := s.boardBase()
	if base == nil {
		return nil, board.Actor{}
	}
	v := viewer{User: access.User{Email: boardSystemUser, Operator: true}}
	return base.With(boardFactory{s: s, v: v}), board.Actor{Email: boardSystemUser, CanRun: true}
}

// BoardEvent applies a verified GitHub webhook event to the board of the project that owns the repository. It
// reports Ignored when no project does, so a webhook installed on a repository the factory does not know is not an
// error.
func (s *Server) BoardEvent(ctx context.Context, event string, body []byte) (board.EventResult, error) {
	if !board.HandlesEvent(event) {
		return board.EventResult{Ignored: "event " + event}, nil
	}
	svc, actor := s.boardSystem()
	if svc == nil {
		return board.EventResult{Ignored: "the board has no database"}, nil
	}
	repo := board.EventRepository(body)
	if repo == "" {
		return board.EventResult{Ignored: "no repository in the payload"}, nil
	}
	cp, ok, err := s.Home.FindProjectByRepo(repo)
	if err != nil {
		return board.EventResult{}, err
	}
	if !ok || cp.Archived {
		return board.EventResult{Ignored: "no active project for " + repo}, nil
	}
	return svc.ApplyEvent(ctx, board.Project{Name: cp.Name, Repository: cp.Repository}, actor, event, body)
}

// startBoardSync runs the background sync of a self-hosted server. A cloud deployment has no long-lived process: it
// follows GitHub through webhooks (BoardEvent) instead.
func (s *Server) startBoardSync() {
	every := s.BoardSyncEvery
	if s.Cloud != nil || every < 0 || s.boardBase() == nil {
		return
	}
	if every == 0 {
		every = boardSyncEvery
	}
	s.boardLoop.once.Do(func() {
		s.boardLoop.stop = make(chan struct{})
		s.boardLoop.done.Go(func() {
			t := time.NewTicker(every)
			defer t.Stop()
			for {
				select {
				case <-s.boardLoop.stop:
					return
				case <-t.C:
					s.syncBoards(every)
				}
			}
		})
	})
}

func (s *Server) stopBoardSync() {
	s.boardLoop.once.Do(func() {})
	s.boardLoop.shut.Do(func() {
		if s.boardLoop.stop != nil {
			close(s.boardLoop.stop)
		}
	})
	s.boardLoop.done.Wait()
}

// syncBoards syncs every active project that has a repository. A project synced less than half a period ago (by
// this or another server) is skipped; the per-project lease and the rate-limit backoff inside Sync do the rest.
func (s *Server) syncBoards(every time.Duration) {
	svc, actor := s.boardSystem()
	if svc == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), max(every, boardSyncEvery))
	defer cancel()
	go func() {
		select {
		case <-s.boardLoop.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	projects, err := s.Home.ConnectedProjects()
	if err != nil {
		s.boardLog("board sync: list projects: %v", err)
		return
	}
	for _, cp := range projects {
		if ctx.Err() != nil {
			return
		}
		if cp.Archived || cp.Repository == "" {
			continue
		}
		p := board.Project{Name: cp.Name, Repository: cp.Repository}
		if st, err := svc.Store.Sync(ctx, p.Name); err == nil && st.LastSyncedAt != nil && time.Since(*st.LastSyncedAt) < every/2 {
			continue
		}
		res, err := svc.Sync(ctx, p, actor)
		if err != nil {
			s.boardLog("board sync %s: %v", p.Name, err)
			continue
		}
		for _, w := range res.Warnings {
			s.boardLog("board sync %s: %s", p.Name, w)
		}
	}
}

func (s *Server) boardLog(format string, args ...any) {
	if s.Log != nil {
		fmt.Fprintf(s.Log, "t12 ui: "+format+"\n", args...)
	}
}
