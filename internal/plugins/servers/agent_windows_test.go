//go:build windows

package servers

import (
	"testing"
	"time"

	"golang.org/x/crypto/ssh/agent"
)

// TestWindowsSSHAgentNonBlocking verifies that talking to the local Windows
// OpenSSH Agent named pipe with x/crypto/ssh/agent's concurrent readLoop +
// Write never deadlocks (regression test for FILE_FLAG_OVERLAPPED).
func TestWindowsSSHAgentNonBlocking(t *testing.T) {
	conn, err := dialSSHAgent()
	if err != nil {
		t.Skipf("Windows OpenSSH agent not available: %v", err)
	}
	defer conn.Close()

	done := make(chan error, 1)
	go func() {
		ag := agent.NewClient(conn)
		_, err := ag.Signers()
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("agent.Signers() failed: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("agent.Signers() deadlocked on Windows named pipe")
	}
}

// TestWindowsSSHAgentCloseUnblocksPendingRead verifies that Close() cancels an
// in-flight Read and waits cleanly for it to exit before closing the handle.
func TestWindowsSSHAgentCloseUnblocksPendingRead(t *testing.T) {
	conn, err := dialSSHAgent()
	if err != nil {
		t.Skipf("Windows OpenSSH agent not available: %v", err)
	}

	readDone := make(chan error, 1)
	go func() {
		buf := make([]byte, 16)
		_, rerr := conn.Read(buf)
		readDone <- rerr
	}()

	time.Sleep(25 * time.Millisecond)
	closeDone := make(chan error, 1)
	go func() {
		closeDone <- conn.Close()
	}()

	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("overlappedPipe.Close() hung while Read was pending")
	}
	select {
	case <-readDone:
	case <-time.After(2 * time.Second):
		t.Fatal("pending overlappedPipe.Read() did not unblock after Close()")
	}
}
