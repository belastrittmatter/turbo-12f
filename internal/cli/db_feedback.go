package cli

import (
	"context"
	"fmt"
	"os"

	"github.com/huyle-gradion/turbo-12f/internal/feedbackdb"
)

// dbMigrateSides brings the schemas of the side databases (chat, feedback) current, each only when it is configured.
func dbMigrateSides(ctx context.Context, e env) error {
	if err := dbMigrateChat(ctx, e); err != nil {
		return err
	}
	return dbMigrateFeedback(ctx, e)
}

// dbStatusSides prints the schema version of each configured side database.
func dbStatusSides(ctx context.Context, e env) error {
	if err := dbStatusChat(ctx, e); err != nil {
		return err
	}
	return dbStatusFeedback(ctx, e)
}

// dbMigrateFeedback brings the feedback database's schema current when T12_FEEDBACK_DATABASE_URL is set; without it
// the feedback tables live in the factory database and are created on first use.
func dbMigrateFeedback(ctx context.Context, e env) error {
	fb, err := feedbackdb.Open(os.Getenv, nil)
	if err != nil || fb == nil {
		return err
	}
	did, err := fb.Migrate(ctx)
	if err != nil {
		return err
	}
	if len(did) == 0 {
		fmt.Fprintf(e.stdout, "feedback db: schema is current (version %d)\n", feedbackdb.Latest())
		return nil
	}
	fmt.Fprintf(e.stdout, "feedback db: applied migrations %v; schema is at version %d\n", did, feedbackdb.Latest())
	return nil
}

func dbStatusFeedback(ctx context.Context, e env) error {
	fb, err := feedbackdb.Open(os.Getenv, nil)
	if err != nil || fb == nil {
		return err
	}
	have, err := fb.Version(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "feedback db: schema version %d of %d\n", have, feedbackdb.Latest())
	return nil
}
