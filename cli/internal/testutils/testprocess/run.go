// Package testprocess manages resources owned by a Go test process.
package testprocess

import (
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// Run cleans up process-owned scratch on return or a catchable interrupt.
func Run(run func() int, cleanup func() error) (code int) {
	var cleanupErr error
	clean := sync.OnceFunc(func() {
		cleanupErr = cleanup()
		if cleanupErr != nil {
			fmt.Fprintln(os.Stderr, "test scratch cleanup:", cleanupErr)
		}
	})

	signals := make(chan os.Signal, 1)
	finished := make(chan struct{})
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer func() {
		signal.Stop(signals)
		close(finished)
		clean()
		if cleanupErr != nil && code == 0 {
			code = 1
		}
	}()
	go func() {
		select {
		case <-finished:
		case sig := <-signals:
			clean()
			if sig == syscall.SIGTERM {
				os.Exit(143)
			}
			os.Exit(130)
		}
	}()
	return run()
}
