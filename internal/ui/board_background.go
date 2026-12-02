package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/access"
	"github.com/huyle-gradion/turbo-12f/internal/board"
	"github.com/huyle-gradion/turbo-12f/internal/connections"
)

const boardSyncEvery = 2 * time.Minute

const boardSystemUser = "board-automation"

type boardLoop struct {
	once sync.Once
	shut sync.Once
	stop chan struct{}
	done sync.WaitGroup
}

func (s *Server) boardBase() *board.Service {
	if s.Board != nil {
		return s.Board
	}
	if s.Home.DB != nil {
		return board.NewService(s.Home.DB, board.NewHTTPGitHub())
	}
	return nil
}

// boardWithGitHub is svc reading and writing GitHub for one project: with the GitHub connection of the person who
// connected the project (as the cloud reads a project's repository), else that of who is acting, else the factory's
// own login. The factory's login cannot see a repository on a person's own account, which left such boards empty: the
// sync read nothing and said GitHub answered 404.
func (s *Server) boardWithGitHub(svc *board.Service, project, who string) *board.Service {
	hg, ok := svc.GitHub.(*board.HTTPGitHub)
	if !ok || s.Home.DB == nil {
		return svc
	}
	fallback := hg.Token
	pick := sync.OnceValue(func() string { return s.projectGitHubToken(context.Background(), project, who) })
	gh := *hg
	gh.Token = func(ctx context.Context) (string, error) {
		if tok := pick(); tok != "" {
			return tok, nil
		}
		return fallback(ctx)
	}
	c := *svc
	c.GitHub = &gh
	return &c
}

func (s *Server) projectGitHubToken(ctx context.Context, project, who string) string {
	var people []string
	if cp, found, err := s.Home.FindProjectByName(project); err == nil && found && strings.Contains(cp.ConnectedBy, "@") {
		people = append(people, strings.ToLower(strings.TrimSpace(cp.ConnectedBy)))
	}
	if who = strings.ToLower(strings.TrimSpace(who)); strings.Contains(who, "@") && !slices.Contains(people, who) {
		people = append(people, who)
	}
	for _, p := range people {
		if tok, err := connections.Open(s.Home).GitHubToken(ctx, p, s.githubApp()); err == nil && tok != "" {
			return tok
		}
	}
	return ""
}

func (s *Server) boardSystem() (*board.Service, board.Actor) {
	base := s.boardBase()
	if base == nil {
		return nil, board.Actor{}
	}
	v := viewer{User: access.User{Email: boardSystemUser, Operator: true}}
	return base.With(boardFactory{s: s, v: v}), board.Actor{Email: boardSystemUser, CanRun: true}
}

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
	return s.boardWithGitHub(svc, cp.Name, "").ApplyEvent(ctx, board.Project{Name: cp.Name, Repository: cp.Repository}, actor, event, body)
}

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
		res, err := s.boardWithGitHub(svc, cp.Name, "").Sync(ctx, p, actor)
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
