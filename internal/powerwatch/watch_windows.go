//go:build windows

package powerwatch

import (
	"sync"
	"syscall"
	"unsafe"
)

const deviceNotifyCallback = 2

var (
	powrprof                  = syscall.NewLazyDLL("powrprof.dll")
	procPowerRegisterResume   = powrprof.NewProc("PowerRegisterSuspendResumeNotification")
	procPowerUnregisterResume = powrprof.NewProc("PowerUnregisterSuspendResumeNotification")
)

type deviceNotifySubscribeParams struct {
	Callback uintptr
	Context  uintptr
}

var (
	cbOnce    sync.Once
	cbPtr     uintptr
	activeMu  sync.RWMutex
	activeCBs = map[uintptr]*Watcher{}
	nextToken uintptr = 1
)

func getPowerCallback() uintptr {
	cbOnce.Do(func() {
		cbPtr = syscall.NewCallback(func(ctx uintptr, eventType uint32, _ uintptr) uintptr {
			if !isResumeEvent(eventType) {
				return 0
			}
			activeMu.RLock()
			w := activeCBs[ctx]
			activeMu.RUnlock()
			if w != nil {
				w.trigger()
			}
			return 0
		})
	})
	return cbPtr
}

// Watcher owns an active OS suspend/resume notification registration.
type Watcher struct {
	mu       sync.Mutex
	closed   bool
	token    uintptr
	handle   uintptr
	onResume func()
	debounce *resumeDebouncer
}

// Start registers for Windows suspend/resume notifications and invokes
// onResume (asynchronously, debounced) whenever the machine wakes up.
func Start(onResume func()) *Watcher {
	if onResume == nil {
		return &Watcher{closed: true}
	}
	w := &Watcher{
		onResume: onResume,
		debounce: newResumeDebouncer(defaultDebounceSpan),
	}
	if procPowerRegisterResume.Find() != nil {
		w.closed = true
		return w
	}

	activeMu.Lock()
	token := nextToken
	nextToken++
	w.token = token
	activeCBs[token] = w
	activeMu.Unlock()

	params := deviceNotifySubscribeParams{
		Callback: getPowerCallback(),
		Context:  token,
	}
	var handle uintptr
	r, _, _ := procPowerRegisterResume.Call(
		deviceNotifyCallback,
		uintptr(unsafe.Pointer(&params)),
		uintptr(unsafe.Pointer(&handle)),
	)
	if r != 0 || handle == 0 {
		activeMu.Lock()
		delete(activeCBs, token)
		activeMu.Unlock()
		w.closed = true
		return w
	}
	w.handle = handle
	return w
}

func (w *Watcher) trigger() {
	w.mu.Lock()
	closed := w.closed
	fn := w.onResume
	w.mu.Unlock()
	if closed || fn == nil {
		return
	}
	if !w.debounce.allow() {
		return
	}
	// Run off the Windows power-manager callback thread so we return 0 immediately.
	go fn()
}

// Close unregisters the suspend/resume notification cleanly.
func (w *Watcher) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	w.closed = true
	h := w.handle
	w.handle = 0
	token := w.token
	w.mu.Unlock()

	activeMu.Lock()
	delete(activeCBs, token)
	activeMu.Unlock()

	if h != 0 && procPowerUnregisterResume.Find() == nil {
		procPowerUnregisterResume.Call(h)
	}
}
