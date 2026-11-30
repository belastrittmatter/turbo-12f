package board

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
	"github.com/huyle-gradion/turbo-12f/internal/imginput"
)

// What a card carries besides its text: the screenshots its author attached and the comments people left on it.
// Both are small documents keyed by the card (the screenshot bytes live in the blob store), so they need no table
// of their own and any process serving the board reads them the same way.
const (
	imagesKind   = "board-images"
	commentsKind = "board-comments"

	// MaxComments bounds one card's thread; MaxComment bounds one comment.
	MaxComments = 200
	MaxComment  = 5000
)

// Image is a screenshot attached to a card.
type Image struct {
	Name  string `json:"name"`
	MIME  string `json:"mime"`
	Bytes int    `json:"bytes"`
	SHA   string `json:"sha"`
}

// Comment is one entry of a card's thread. Mirrored is true when it also reached the GitHub issue.
type Comment struct {
	ID       string    `json:"id"`
	By       string    `json:"by"`
	At       time.Time `json:"at"`
	Text     string    `json:"text"`
	Mirrored bool      `json:"mirrored"`
}

// AddImages stores the screenshots of a card, after the ones it already has.
func (s *Store) AddImages(ctx context.Context, issueID string, in []imginput.Input) ([]Image, error) {
	if err := imginput.ValidateBatchCount(len(in)); err != nil {
		return nil, invalid("%v", err)
	}
	added := make([]Image, 0, len(in))
	for _, img := range in {
		sha, err := s.db.PutBlob(ctx, img.Data)
		if err != nil {
			return nil, err
		}
		added = append(added, Image{Name: img.Name, MIME: img.MIMEType, Bytes: len(img.Data), SHA: sha})
	}
	if len(added) == 0 {
		return nil, nil
	}
	_, err := s.db.UpdateDoc(ctx, imagesKind, issueID, func(cur json.RawMessage, exists bool) (any, error) {
		var have []Image
		if exists {
			if err := json.Unmarshal(cur, &have); err != nil {
				return nil, err
			}
		}
		if len(have)+len(added) > imginput.MaxPerTurn {
			return nil, invalid("a ticket carries at most %d screenshots", imginput.MaxPerTurn)
		}
		return append(have, added...), nil
	})
	return added, err
}

// Images lists a card's screenshots.
func (s *Store) Images(ctx context.Context, issueID string) ([]Image, error) {
	d, err := s.db.GetDoc(ctx, imagesKind, issueID)
	if errors.Is(err, db.ErrNotFound) {
		return []Image{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Image
	if err := d.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// ImageData reads the n-th screenshot of a card (from 0).
func (s *Store) ImageData(ctx context.Context, issueID string, n int) (Image, []byte, error) {
	all, err := s.Images(ctx, issueID)
	if err != nil {
		return Image{}, nil, err
	}
	if n < 0 || n >= len(all) {
		return Image{}, nil, ErrNotFound
	}
	data, err := s.db.GetBlob(ctx, all[n].SHA)
	return all[n], data, err
}

// Comments reads a card's thread, oldest first.
func (s *Store) Comments(ctx context.Context, issueID string) ([]Comment, error) {
	d, err := s.db.GetDoc(ctx, commentsKind, issueID)
	if errors.Is(err, db.ErrNotFound) {
		return []Comment{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Comment
	if err := d.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// AddComment appends to a card's thread and returns it as stored.
func (s *Store) AddComment(ctx context.Context, issueID string, c Comment) (Comment, error) {
	_, err := s.db.UpdateDoc(ctx, commentsKind, issueID, func(cur json.RawMessage, exists bool) (any, error) {
		var have []Comment
		if exists {
			if err := json.Unmarshal(cur, &have); err != nil {
				return nil, err
			}
		}
		if len(have) >= MaxComments {
			return nil, invalid("this ticket has as many comments as it can take")
		}
		c.ID = fmt.Sprintf("c%d", len(have)+1)
		return append(have, c), nil
	})
	return c, err
}

// MarkMirrored records that a comment reached GitHub.
func (s *Store) MarkMirrored(ctx context.Context, issueID, commentID string) error {
	_, err := s.db.UpdateDoc(ctx, commentsKind, issueID, func(cur json.RawMessage, exists bool) (any, error) {
		var have []Comment
		if exists {
			if err := json.Unmarshal(cur, &have); err != nil {
				return nil, err
			}
		}
		for i := range have {
			if have[i].ID == commentID {
				have[i].Mirrored = true
			}
		}
		return have, nil
	})
	return err
}

// Comment adds a comment to a card and, when the card has a GitHub issue, posts it there under the author's name.
// A GitHub that does not take it leaves the comment on the board and says so.
func (s *Service) Comment(ctx context.Context, p Project, actor Actor, id, text string) (Outcome, error) {
	text = strings.TrimSpace(text)
	switch {
	case text == "":
		return Outcome{}, invalid("write a comment first")
	case len([]rune(text)) > MaxComment:
		return Outcome{}, invalid("the comment is longer than %d characters", MaxComment)
	}
	iss, err := s.Store.Get(ctx, p.Name, id)
	if err != nil {
		return Outcome{}, err
	}
	now := s.now()
	c, err := s.Store.AddComment(ctx, iss.ID, Comment{By: actor.Email, At: now, Text: text})
	if err != nil {
		return Outcome{}, err
	}
	s.audit(ctx, p, Audit{At: now, By: actor.Email, Action: "commented", Issue: iss.ID, Number: iss.Number})
	out := Outcome{Issue: iss}
	if iss.GitHub != nil && s.ghOn(p) {
		body := fmt.Sprintf("**%s** commented from the factory:\n\n%s", actor.Email, text)
		if err := s.GitHub.CommentIssue(ctx, p.Repository, iss.GitHub.Number, body); err != nil {
			out.Warnings = append(out.Warnings, "The comment is saved on the board, but GitHub did not take it yet: "+err.Error())
		} else {
			_ = s.Store.MarkMirrored(ctx, iss.ID, c.ID)
		}
	}
	return out, nil
}
