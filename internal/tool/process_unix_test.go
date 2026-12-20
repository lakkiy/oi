//go:build unix

package tool

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestCancelBashProcessGroup(t *testing.T) {
	b := testShell(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		// The child inherits the output pipe. Killing only Bash leaves the
		// pipe open until WaitDelay forces it closed and the child keeps working.
		_, err := b.Run(ctx, "(sleep 1; touch survived) & touch ready; wait", 10)
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(b.Dir, "ready")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("shell did not start")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled process returned %v", err)
	}
	if _, err := os.Stat(filepath.Join(b.Dir, "survived")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("child command survived cancellation")
	}
}
