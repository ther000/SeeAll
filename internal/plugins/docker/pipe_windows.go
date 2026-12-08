//go:build windows

package docker

import (
	"context"
	"errors"
	"io"
	"net"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const defaultPipePath = `\\.\pipe\docker_engine`

var (
	kernel32DLL        = syscall.NewLazyDLL("kernel32.dll")
	procWaitNamedPipeW = kernel32DLL.NewProc("WaitNamedPipeW")
)

func dialDockerEngine(ctx context.Context, pipePath string) (net.Conn, error) {
	if pipePath == "" {
		pipePath = defaultPipePath
	}
	ptr, err := windows.UTF16PtrFromString(pipePath)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(800 * time.Millisecond)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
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
			return newPipeConn(h, pipePath), nil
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

type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }

// pipeConn wraps an overlapped Windows named pipe handle as a net.Conn with
// reference counting so Close safely cancels pending I/O before CloseHandle.
type pipeConn struct {
	mu       sync.Mutex
	cond     *sync.Cond
	h        windows.Handle
	addr     pipeAddr
	closed   bool
	inFlight int
	readDL   time.Time
	writeDL  time.Time
}

func newPipeConn(h windows.Handle, path string) *pipeConn {
	c := &pipeConn{h: h, addr: pipeAddr(path)}
	c.cond = sync.NewCond(&c.mu)
	return c
}

func (c *pipeConn) acquire() (windows.Handle, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.h == windows.InvalidHandle {
		return windows.InvalidHandle, false
	}
	c.inFlight++
	return c.h, true
}

func (c *pipeConn) release() {
	c.mu.Lock()
	c.inFlight--
	if c.inFlight == 0 {
		c.cond.Broadcast()
	}
	c.mu.Unlock()
}

func (c *pipeConn) waitMs(dl time.Time) uint32 {
	const fallbackMs = 5000
	if dl.IsZero() {
		return fallbackMs
	}
	rem := time.Until(dl)
	if rem <= 0 {
		return 1
	}
	ms := uint32(rem / time.Millisecond)
	if ms == 0 {
		return 1
	}
	return ms
}

func (c *pipeConn) Read(b []byte) (int, error) {
	h, ok := c.acquire()
	if !ok {
		return 0, io.EOF
	}
	defer c.release()

	c.mu.Lock()
	dl := c.readDL
	c.mu.Unlock()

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
		if isPipeDone(err) {
			return 0, io.EOF
		}
		return 0, err
	}

	st, waitErr := windows.WaitForSingleObject(ev, c.waitMs(dl))
	if waitErr != nil || st == uint32(windows.WAIT_TIMEOUT) {
		_ = windows.CancelIoEx(h, &ov)
		_ = windows.GetOverlappedResult(h, &ov, &done, true)
		if waitErr != nil {
			return 0, waitErr
		}
		return 0, osTimeoutError{}
	}
	if err := windows.GetOverlappedResult(h, &ov, &done, true); err != nil {
		if isPipeDone(err) {
			return 0, io.EOF
		}
		return 0, err
	}
	return int(done), nil
}

func (c *pipeConn) Write(b []byte) (int, error) {
	h, ok := c.acquire()
	if !ok {
		return 0, errors.New("pipe closed")
	}
	defer c.release()

	c.mu.Lock()
	dl := c.writeDL
	c.mu.Unlock()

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

	st, waitErr := windows.WaitForSingleObject(ev, c.waitMs(dl))
	if waitErr != nil || st == uint32(windows.WAIT_TIMEOUT) {
		_ = windows.CancelIoEx(h, &ov)
		_ = windows.GetOverlappedResult(h, &ov, &done, true)
		if waitErr != nil {
			return 0, waitErr
		}
		return 0, osTimeoutError{}
	}
	if err := windows.GetOverlappedResult(h, &ov, &done, true); err != nil {
		return 0, err
	}
	return int(done), nil
}

func (c *pipeConn) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	h := c.h
	if h != windows.InvalidHandle {
		_ = windows.CancelIoEx(h, nil)
	}
	for c.inFlight > 0 {
		c.cond.Wait()
	}
	c.h = windows.InvalidHandle
	c.mu.Unlock()
	if h != windows.InvalidHandle {
		return windows.CloseHandle(h)
	}
	return nil
}

func (c *pipeConn) LocalAddr() net.Addr  { return c.addr }
func (c *pipeConn) RemoteAddr() net.Addr { return c.addr }
func (c *pipeConn) SetDeadline(t time.Time) error {
	c.mu.Lock()
	c.readDL, c.writeDL = t, t
	c.mu.Unlock()
	return nil
}
func (c *pipeConn) SetReadDeadline(t time.Time) error {
	c.mu.Lock()
	c.readDL = t
	c.mu.Unlock()
	return nil
}
func (c *pipeConn) SetWriteDeadline(t time.Time) error {
	c.mu.Lock()
	c.writeDL = t
	c.mu.Unlock()
	return nil
}

func isPipeDone(err error) bool {
	return err == windows.ERROR_BROKEN_PIPE ||
		err == windows.ERROR_PIPE_NOT_CONNECTED ||
		err == windows.ERROR_OPERATION_ABORTED
}

type osTimeoutError struct{}

func (osTimeoutError) Error() string   { return "docker pipe timeout" }
func (osTimeoutError) Timeout() bool   { return true }
func (osTimeoutError) Temporary() bool { return true }
