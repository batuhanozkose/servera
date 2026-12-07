//go:build windows

package cli

import (
	"context"
	"os"
	"time"

	"golang.org/x/term"
)

// watchResize polls the console size, since Windows has no resize signal.
func watchResize(ctx context.Context) <-chan struct{} {
	out := make(chan struct{}, 1)
	go func() {
		w0, h0, _ := term.GetSize(int(os.Stdout.Fd()))
		t := time.NewTicker(500 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && (w != w0 || h != h0) {
					w0, h0 = w, h
					select {
					case out <- struct{}{}:
					default:
					}
				}
			}
		}
	}()
	return out
}
