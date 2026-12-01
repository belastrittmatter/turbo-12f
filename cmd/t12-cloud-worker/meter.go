package main

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/huyle-gradion/turbo-12f/internal/db"
)

// startDBMeter saves this run's database transfer to db_usage once a minute while it works, and once more when stop
// is called. A run the workflow cancels gets SIGINT/SIGTERM and is gone after a few seconds: the transfer is saved
// first, then the signal does what it would have done.
func startDBMeter(c *db.Client) (stop func()) {
	m := db.NewMeter(c, db.SourceWorker)
	ctx, cancel := context.WithCancel(context.Background())
	var loop sync.WaitGroup
	loop.Go(func() { m.Run(ctx) })

	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		select {
		case sig := <-sigs:
			flush, done := context.WithTimeout(context.Background(), 5*time.Second)
			_ = m.Flush(flush)
			done()
			signal.Reset(syscall.SIGINT, syscall.SIGTERM)
			_ = syscall.Kill(os.Getpid(), sig.(syscall.Signal))
		case <-ctx.Done():
		}
	}()
	return func() {
		signal.Stop(sigs)
		cancel()
		loop.Wait()
	}
}
