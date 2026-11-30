package ui

import (
	"testing"

	"github.com/huyle-gradion/turbo-12f/internal/board"
	"github.com/huyle-gradion/turbo-12f/internal/cloud/kanban"
)

// The board reads the labels the factory writes; the two packages cannot import each other's constants without pulling
// the whole factory into the board, so this keeps the literals equal.
func TestBoardAndFactoryAgreeOnTheirLabels(t *testing.T) {
	if board.LabelFactory != kanban.LabelFactory || board.LabelReady != kanban.LabelReady {
		t.Fatalf("board %q/%q, factory %q/%q", board.LabelFactory, board.LabelReady, kanban.LabelFactory, kanban.LabelReady)
	}
}
