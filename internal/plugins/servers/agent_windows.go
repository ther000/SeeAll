//go:build windows

package servers

import (
	"errors"
	"io"
	"net"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	windowsOpenSSHAgentPipe = `\\.\pipe\openssh-ssh-agent`
	agentIOMaxWaitMs        = 3000
)

var (
	kernel32DLL        = syscall.NewLazyDLL("kernel32.dll")
	procWaitNamedPipeW = kernel32DLL.NewProc("WaitNamedPipeW")
)

// dialSSHAgent connects to the local OpenSSH authentication agent.
// On Windows it checks SSH_AUTH_SOCK (if pointing to a Unix socket) and falls
// back to the standard Windows OpenSSH named pipe using overlapped I/O so
// concurrent Read and Write calls (used by x/crypto/ssh/agent) never deadlock.
func dialSSHAgent() (io.ReadWriteCloser, error) {
	if sock := os.Getenv("SSH_AUTH_SOCK"); sock != "" {
		if c, err := net.DialTimeout("unix", sock, 500*time.Millisecond); err == nil {
			return c, nil
		}
	}
	return dialWindowsNamedPipe(windowsOpenSSHAgentPipe, 300*time.Millisecond)
}

func dialWindowsNamedPipe(path string, timeout time.Duration) (io.ReadWriteCloser, error) {
	ptr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(timeout)
	for {
		h, err := windows.CreateFile(
			ptr,
			windows.GENERIC_READ|windows.GENERIC_WRITE,
			0,
			nil,
			windows.OPEN_EXISTING,
			windows.FILE_FLAG_OVERLAPPED,
			0,
		)
		if err == nil {
			return newOverlappedPipe(h), nil
		}
		if err != windows.ERROR_PIPE_BUSY {
			return nil, err
		}
		rem := time.Until(deadline)
		if rem <= 0 {
			return nil, err
		}
		ms := uint32(rem / time.Millisecond)
		if ms == 0 {
			ms = 1
		}
		_, _, _ = procWaitNamedPipeW.Call(uintptr(unsafe.Pointer(ptr)), uintptr(ms))
	}
}

// overlappedPipe wraps a Windows overlapped named pipe handle with reference
// counting so Close cancels pending I/O and waits for every in-flight Read and
// Write to finish (via GetOverlappedResult) before calling CloseHandle. This
// prevents both handle-reuse races and dangling OVERLAPPED kernel writes.
type overlappedPipe struct {
	mu       sync.Mutex
	cond     *sync.Cond
	h        windows.Handle
	closed   bool
	inFlight int
}

func newOverlappedPipe(h windows.Handle) *overlappedPipe {
	p := &overlappedPipe{h: h}
	p.cond = sync.NewCond(&p.mu)
	return p
}

func (p *overlappedPipe) acquire() (windows.Handle, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.h == windows.InvalidHandle {
		return windows.InvalidHandle, false
	}
	p.inFlight++
	return p.h, true
}

func (p *overlappedPipe) release() {
	p.mu.Lock()
	p.inFlight--
	if p.inFlight == 0 {
		p.cond.Broadcast()
	}
	p.mu.Unlock()
}

func (p *overlappedPipe) isClosed() bool {
	p.mu.Lock()
	c := p.closed
	p.mu.Unlock()
	return c
}

func (p *overlappedPipe) Read(b []byte) (int, error) {
	h, ok := p.acquire()
	if !ok {
		return 0, io.EOF
	}
	defer p.release()

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)

	var ov windows.Overlapped
	ov.HEvent = ev
	var done uint32
	err = windows.ReadFile(h, b, &done, &ov)
	if err == nil {
		return int(done), nil
	}
	if err != windows.ERROR_IO_PENDING {
		if isPipeClosedErr(err) || p.isClosed() {
			return 0, io.EOF
		}
		return 0, err
	}

	// Wait with bounded timeout so a wedged agent cannot hang Stop()/dial()
	// forever; if timed out, cancel and wait for kernel completion before
	// returning so ov and b remain valid until Windows finishes cancelling.
	st, waitErr := windows.WaitForSingleObject(ev, agentIOMaxWaitMs)
	if waitErr != nil || st == uint32(windows.WAIT_TIMEOUT) {
		_ = windows.CancelIoEx(h, &ov)
		_ = windows.GetOverlappedResult(h, &ov, &done, true)
		if p.isClosed() {
			return 0, io.EOF
		}
		if waitErr != nil {
			return 0, waitErr
		}
		return 0, errors.New("ssh agent read timeout")
	}
	if err := windows.GetOverlappedResult(h, &ov, &done, true); err != nil {
		if isPipeClosedErr(err) || p.isClosed() {
			return 0, io.EOF
		}
		return 0, err
	}
	return int(done), nil
}

func (p *overlappedPipe) Write(b []byte) (int, error) {
	h, ok := p.acquire()
	if !ok {
		return 0, errors.New("pipe closed")
	}
	defer p.release()

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(ev)

	var ov windows.Overlapped
	ov.HEvent = ev
	var done uint32
	err = windows.WriteFile(h, b, &done, &ov)
	if err == nil {
		return int(done), nil
	}
	if err != windows.ERROR_IO_PENDING {
		return 0, err
	}

	st, waitErr := windows.WaitForSingleObject(ev, agentIOMaxWaitMs)
	if waitErr != nil || st == uint32(windows.WAIT_TIMEOUT) {
		_ = windows.CancelIoEx(h, &ov)
		_ = windows.GetOverlappedResult(h, &ov, &done, true)
		if waitErr != nil {
			return 0, waitErr
		}
		return 0, errors.New("ssh agent write timeout")
	}
	if err := windows.GetOverlappedResult(h, &ov, &done, true); err != nil {
		return 0, err
	}
	return int(done), nil
}

func (p *overlappedPipe) Close() error {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil
	}
	p.closed = true
	h := p.h
	if h != windows.InvalidHandle {
		// Cancel all pending I/O while handle is still valid.
		_ = windows.CancelIoEx(h, nil)
	}
	for p.inFlight > 0 {
		p.cond.Wait()
	}
	p.h = windows.InvalidHandle
	p.mu.Unlock()

	if h != windows.InvalidHandle {
		return windows.CloseHandle(h)
	}
	return nil
}

func isPipeClosedErr(err error) bool {
	return err == windows.ERROR_BROKEN_PIPE ||
		err == windows.ERROR_PIPE_NOT_CONNECTED ||
		err == windows.ERROR_OPERATION_ABORTED
}
