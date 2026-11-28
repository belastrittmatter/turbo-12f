package contextcreator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/huyle-gradion/turbo-12f/internal/adapters/common"
	"github.com/huyle-gradion/turbo-12f/internal/adapters/intake"
)

// The GitHub channel: a conversation can start from an issue (`start --github owner/repo#N`), the Context creator's
// messages are posted as comments on it, and `poll` reads the opener's new comments and gives them to Step as
// one reply. It reaches GitHub the way the github-issues intake adapter does: $GITHUB_TOKEN as a bearer token,
// the same API base URL (--github-api-base overrides it).

type githubIssue struct {
	repo   string
	number int
	author string
	title  string
	body   string
}

// request is what the issue asks for: its title, then its text.
func (i githubIssue) request() string {
	return strings.TrimSpace(strings.TrimSpace(i.title) + "\n\n" + strings.TrimSpace(i.body))
}

type githubComment struct {
	id     int64
	author string
	body   string
}

var issueRefRe = regexp.MustCompile(`^([A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+)#([1-9][0-9]*)$`)

func (e *Engine) githubAccess() (base, token string, err error) {
	token = e.getenv(intake.GitHubTokenEnv)
	if token == "" {
		return "", "", fmt.Errorf("%s is not set: the GitHub channel needs the token the github-issues intake adapter uses", intake.GitHubTokenEnv)
	}
	base = e.GitHubAPI
	if base == "" {
		base = intake.GitHubAPIBase
	}
	return strings.TrimRight(base, "/"), token, nil
}

func numberOf(v any) int64 {
	switch n := v.(type) {
	case json.Number:
		i, _ := n.Int64()
		return i
	case float64:
		return int64(n)
	case int:
		return int64(n)
	case int64:
		return n
	}
	return 0
}

func (e *Engine) readIssue(ref string) (*githubIssue, error) {
	m := issueRefRe.FindStringSubmatch(ref)
	if m == nil {
		return nil, &usageError{"--github must be owner/repo#N, not " + strconv.Quote(ref)}
	}
	base, token, err := e.githubAccess()
	if err != nil {
		return nil, err
	}
	resp := common.OSEnv().Request("GET", fmt.Sprintf("%s/repos/%s/issues/%s", base, m[1], m[2]), token, nil, 0)
	obj, ok := resp.Body.(map[string]any)
	if resp.Status != 200 || !ok {
		_, detail := common.ReadOutcome(resp)
		return nil, fmt.Errorf("could not read issue %s: %s", ref, detail)
	}
	n, _ := strconv.Atoi(m[2])
	issue := &githubIssue{repo: m[1], number: n, author: common.Str(common.Dig(obj, "user", "login")),
		title: common.Str(obj["title"]), body: common.Str(obj["body"])}
	if issue.author == "" {
		return nil, fmt.Errorf("issue %s has no author the factory can name as its opener", ref)
	}
	return issue, nil
}

func (e *Engine) listComments(s *Source) ([]githubComment, error) {
	base, token, err := e.githubAccess()
	if err != nil {
		return nil, err
	}
	var out []githubComment
	for page := 1; page <= 50; page++ {
		url := fmt.Sprintf("%s/repos/%s/issues/%d/comments?per_page=100&page=%d", base, s.Repo, s.Issue, page)
		resp := common.OSEnv().Request("GET", url, token, nil, 0)
		list, ok := resp.Body.([]any)
		if resp.Status != 200 || (!ok && resp.Body != nil) {
			_, detail := common.ReadOutcome(resp)
			return nil, fmt.Errorf("could not read the comments of %s#%d: %s", s.Repo, s.Issue, detail)
		}
		for _, raw := range list {
			c, _ := raw.(map[string]any)
			out = append(out, githubComment{id: numberOf(c["id"]), author: common.Str(common.Dig(c, "user", "login")), body: common.Str(c["body"])})
		}
		if len(list) < 100 {
			break
		}
	}
	return out, nil
}

func (e *Engine) postComment(s *Source, body string) (int64, error) {
	base, token, err := e.githubAccess()
	if err != nil {
		return 0, err
	}
	url := fmt.Sprintf("%s/repos/%s/issues/%d/comments", base, s.Repo, s.Issue)
	resp := common.OSEnv().Request("POST", url, token, map[string]any{"body": body}, 0)
	obj, ok := resp.Body.(map[string]any)
	if resp.Status != 201 || !ok {
		_, detail := common.MutationOutcome(resp)
		return 0, fmt.Errorf("could not post to %s#%d: %s", s.Repo, s.Issue, detail)
	}
	return numberOf(obj["id"]), nil
}

// mutate changes a conversation's state under its lock.
func (e *Engine) mutate(id string, fn func(*State)) error {
	unlock, err := e.store.Lock(id)
	if err != nil {
		return err
	}
	defer unlock()
	st, err := e.store.Load(id)
	if err != nil {
		return err
	}
	fn(st)
	return e.store.Save(st, e.Now())
}

// commentText is what a step has for the person, as one comment: the Context creator's messages with their
// recommended answers and options as a list (a comment is free text), and the factory's notes.
func commentText(res *Result) string {
	var parts []string
	for _, o := range res.Outputs {
		switch {
		case o.Contact != nil && o.Handover:
			parts = append(parts, strings.TrimSpace(o.Contact.Message))
		case o.Contact != nil:
			parts = append(parts, ContactText(*o.Contact, false))
		case !o.Local:
			if note := strings.TrimSpace(o.Note); note != "" {
				parts = append(parts, note)
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

// deliverGitHub posts what a step has for the person as a comment on the conversation's issue, and remembers the
// comment (so a poll never reads it back) and the turn it carried.
func (e *Engine) deliverGitHub(id string, res *Result) error {
	st, err := e.store.Load(id)
	if err != nil {
		return err
	}
	if st.Source == nil || st.Source.Kind != SourceGitHub {
		return nil
	}
	text := commentText(res)
	if text == "" {
		return nil
	}
	commentID, err := e.postComment(st.Source, text)
	if err != nil {
		return fmt.Errorf("%v; the conversation keeps its message: the next poll posts it again", err)
	}
	turn := 0
	if c := res.Contact(); c != nil {
		turn = c.Turn
	}
	return e.mutate(id, func(st *State) {
		st.Source.Own = append(st.Source.Own, commentID)
		if turn > st.Source.PostedTurn {
			st.Source.PostedTurn = turn
		}
	})
}

// Poll reads the new comments of the opener on the issue of one GitHub conversation (id) or of every open one
// (id ""), feeds them to Step as one reply, and posts the answer. A conversation that is paused because a session
// failed is resumed; one that waits for a problem to be shown or for the person only moves on a new comment.
func (e *Engine) Poll(ctx context.Context, id string) error {
	if err := e.checkOptions(); err != nil {
		return err
	}
	ids := []string{id}
	if id == "" {
		states, errs := e.store.List()
		for _, err := range errs {
			fmt.Fprintf(e.Stderr, "unreadable: %v\n", err)
		}
		ids = nil
		for _, st := range states {
			if st.Source != nil && st.Source.Kind == SourceGitHub && (st.Status == StatusDrafting || st.Status == StatusReady) {
				ids = append(ids, st.ID)
			}
		}
		if len(ids) == 0 {
			e.printf("no open conversation started from a GitHub issue\n")
		}
	}
	var errs []error
	for _, one := range ids {
		action, err := e.pollOne(ctx, one)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %v", one, err))
			continue
		}
		e.printf("%s: %s\n", one, action)
	}
	return errors.Join(errs...)
}

func (e *Engine) pollOne(ctx context.Context, id string) (string, error) {
	st, err := e.store.Load(id)
	if err != nil {
		return "", err
	}
	if st.Source == nil || st.Source.Kind != SourceGitHub {
		return "", errors.New("it was not started from a GitHub issue")
	}
	if st.Status != StatusDrafting && st.Status != StatusReady {
		return "", fmt.Errorf("it is %s: it takes no more replies", st.Status)
	}
	if resumable(st) && st.PausedFor != PausedProblem {
		res, err := e.Step(ctx, id, Event{Type: EventResume, Channel: ChannelGitHub, Author: st.Opener})
		if res != nil {
			if derr := e.deliverGitHub(id, res); derr != nil {
				err = errors.Join(err, derr)
			}
		}
		return "resumed (" + st.PausedFor + ")", err
	}
	comments, err := e.listComments(st.Source)
	if err != nil {
		return "", err
	}
	var words []string
	var newest int64
	for _, c := range comments {
		if c.id <= st.Source.LastComment {
			continue
		}
		newest = max(newest, c.id)
		own := false
		for _, o := range st.Source.Own {
			own = own || o == c.id
		}
		if !own && c.author == st.Opener && strings.TrimSpace(c.body) != "" {
			words = append(words, strings.TrimSpace(c.body))
		}
	}
	if len(words) == 0 {
		if newest > 0 {
			if err := e.mutate(id, func(st *State) { st.Source.LastComment = max(st.Source.LastComment, newest) }); err != nil {
				return "", err
			}
		}
		if out, err := e.unposted(st); err != nil {
			return "", err
		} else if out != nil {
			if err := e.deliverGitHub(id, &Result{ID: id, Outputs: []Output{*out}}); err != nil {
				return "", err
			}
			return "posted the message that was waiting", nil
		}
		return "no new comment from " + st.Opener, nil
	}
	res, err := e.Step(ctx, id, Event{Type: EventPersonReply, Channel: ChannelGitHub, Author: st.Opener, Text: strings.Join(words, "\n\n"), Cursor: newest})
	if res != nil {
		if derr := e.deliverGitHub(id, res); derr != nil {
			err = errors.Join(err, derr)
		}
	}
	return fmt.Sprintf("read %d new comment(s) and answered", len(words)), err
}

// unposted is what the opener has not been sent: the message that waits for their answer, or the hand-over of a
// conversation that is ready, when posting it failed. nil when there is none.
func (e *Engine) unposted(st *State) (*Output, error) {
	switch {
	case st.PausedFor == PausedPerson && st.Pending != nil && st.Source.PostedTurn < st.Pending.Turn:
		return &Output{Contact: st.Pending}, nil
	case st.Status == StatusReady && st.Source.PostedTurn < st.Turns:
		turns, err := e.store.Transcript(st.ID)
		if err != nil {
			return nil, err
		}
		for _, turn := range slices.Backward(turns) {
			if t := turn; t.Speaker == SpeakerCreator && t.Done && !t.Withheld {
				return &Output{Handover: true, Contact: &Contact{Move: t.Move, Turn: t.N, Message: strings.TrimRight(t.Message, "\n")}}, nil
			}
		}
	}
	return nil, nil
}
