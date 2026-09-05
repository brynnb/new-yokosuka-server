package scriptruntime

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSessionDrainsFinalEventsAfterProcessExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses a POSIX shell")
	}
	program := filepath.Join(t.TempDir(), "runtime")
	if err := os.WriteFile(program, []byte("#!/bin/sh\nread input\nprintf '%s\\n' '{\"type\":\"nodeStart\",\"sequence\":1,\"node\":\"Start\"}' '{\"type\":\"complete\",\"sequence\":2}'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	bridge, err := NewBridge(program)
	if err != nil {
		t.Fatal(err)
	}
	session, err := bridge.Start(StartRequest{Program: []byte{1}, StartNode: "Start"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	select {
	case err := <-session.wait:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("fixture did not exit")
	}
	for _, expected := range []string{"nodeStart", "complete"} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		event, err := session.Exchange(ctx, nil)
		cancel()
		if err != nil || event.Type != expected {
			t.Fatalf("after process exit: event=%s, err=%v, want %s", event.Type, err, expected)
		}
	}
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
}
