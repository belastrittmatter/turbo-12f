package cli

import (
	"context"
	"sync"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

const signalFlushLimit = 2 * time.Second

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
