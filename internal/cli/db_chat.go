package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/huyle-gradion/turbo-12f/internal/chatdb"
	"github.com/huyle-gradion/turbo-12f/internal/db/schema"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

var errNoChatDatabase = errors.New(chatdb.EnvURL + " is not set: there is no chat database to copy into; set it to the pooled Neon connection string of the chat project")

// dbMigrateChat brings the chat database's schema current when one is configured; without one it does nothing.
func dbMigrateChat(ctx context.Context, e env) error {
	chat, err := chatdb.Open(os.Getenv)
	if err != nil || chat == nil {
		return err
	}
	did, err := chat.Migrate(ctx)
	if err != nil {
		return err
	}
	if len(did) == 0 {
		fmt.Fprintf(e.stdout, "chat db: schema is current (version %d)\n", chatdb.Latest())
		return nil
	}
	fmt.Fprintf(e.stdout, "chat db: applied migrations %v; schema is at version %d\n", did, chatdb.Latest())
	return nil
}

// dbStatusChat prints the chat database's schema version when one is configured.
func dbStatusChat(ctx context.Context, e env) error {
	chat, err := chatdb.Open(os.Getenv)
	if err != nil || chat == nil {
		return err
	}
	have, err := chat.Version(ctx)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "chat db: schema version %d of %d\n", have, chatdb.Latest())
	return nil
}

// dbCopyChat copies every existing conversation transcript from the factory database into the chat database. It can
// be run again at any time: it writes only what is missing or changed.
func dbCopyChat(ctx context.Context, e env, homeFlag string) error {
	chat, err := chatdb.Open(os.Getenv)
	if err != nil {
		return err
	}
	if chat == nil {
		return errNoChatDatabase
	}
	dir, err := record.ResolveHome(homeFlag)
	if err != nil {
		return err
	}
	if dir, err = filepath.Abs(dir); err != nil {
		return err
	}
	c, err := schema.Open(ctx)
	if err != nil {
		return err
	}
	h, err := record.Open(c, dir)
	if err != nil {
		return err
	}
	rep, err := chatdb.Backfill(ctx, h, chat, func(f string, a ...any) { fmt.Fprintf(e.stdout, f+"\n", a...) })
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "chat db: %d conversations read, %d messages seen, %d rows written\n", rep.Conversations, rep.Messages, rep.Written)
	if len(rep.Failed) > 0 {
		fmt.Fprintf(e.stderr, "t12: %d conversations could not be copied; fix the cause and run `t12 db copy-chat` again, it is idempotent\n", len(rep.Failed))
		return errFailed
	}
	return nil
}
