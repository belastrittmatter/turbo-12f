package cli

import (
	"context"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// signalFlushLimit bounds the write of the transfer when a signal is ending the command: the process is on its way out.
const signalFlushLimit = 2 * time.Second

// meterDB saves what c reads from the database to db_usage as the worker's: a `t12` the cloud worker spawns is part of
// the worker's transfer. It saves once a minute while the command runs, and stop saves the rest; flush is for the one
// exit that does not return through Main (a signal). Best effort: a failed write is only logged.
func meterDB(c *db.Client) (flush, stop func()) {
	m := db.NewMeter(c, db.SourceWorker)
	ctx, cancel := context.WithCancel(context.Background())
	var loop sync.WaitGroup
	loop.Go(func() { m.Run(ctx) })
	flush = func() {
		f, done := context.WithTimeout(context.Background(), signalFlushLimit)
		defer done()
		_ = m.Flush(f)
	}
	stop = func() {
		cancel()
		loop.Wait()
	}
	return flush, stop
}
