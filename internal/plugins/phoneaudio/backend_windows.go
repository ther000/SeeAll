//go:build windows

package phoneaudio

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type guid struct {
	data1 uint32
	data2 uint16
	data3 uint16
	data4 [8]byte
}

var (
	// WinRT IIDs verified against Windows SDK 10.0.26100.0 headers.
	iidIAsyncInfo = guid{
		0x00000036, 0x0000, 0x0000,
		[8]byte{0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIClosable = guid{
		0x30d5a829, 0x7fa4, 0x4026,
		[8]byte{0x83, 0xbb, 0xd7, 0x5b, 0xae, 0x4e, 0xa9, 0x9e},
	}
	iidIDeviceInformationStatics = guid{
		0xc17f100e, 0x3a46, 0x4a78,
		[8]byte{0x80, 0x13, 0x76, 0x9d, 0xc9, 0xb9, 0x73, 0x90},
	}
	iidIAudioPlaybackConnectionStatics = guid{
		0xe60963a2, 0x69e6, 0x5ffc,
		[8]byte{0x9e, 0x13, 0x82, 0x4a, 0x85, 0x21, 0x3d, 0xaf},
	}

	combase                       = syscall.NewLazyDLL("combase.dll")
	procRoInitialize              = combase.NewProc("RoInitialize")
	procRoUninitialize            = combase.NewProc("RoUninitialize")
	procRoGetActivationFactory    = combase.NewProc("RoGetActivationFactory")
	procWindowsCreateString       = combase.NewProc("WindowsCreateString")
	procWindowsDeleteString       = combase.NewProc("WindowsDeleteString")
	procWindowsGetStringRawBuffer = combase.NewProc("WindowsGetStringRawBuffer")
)

const (
	roInitMultithreaded = 1
	rpcEChangedMode     = 0x80010106

	asyncStatusStarted   = 0
	asyncStatusCompleted = 1
	asyncStatusCanceled  = 2
	asyncStatusError     = 3

	connStateClosed = 0
	connStateOpened = 1

	openStatusSuccess         = 0
	openStatusRequestTimedOut = 1
	openStatusDeniedBySystem  = 2
	openStatusUnknownFailure  = 3

	findAsyncTimeout = 10 * time.Second
	openAsyncTimeout = 15 * time.Second
)

type winrtOp struct {
	fn   func(w *winrtBackend)
	done chan struct{}
}

// winrtBackend owns all Windows.Media.Audio.AudioPlaybackConnection calls on a
// dedicated OS thread initialized in COM MTA so live connections stay valid
// until explicitly disconnected or closed.
type winrtBackend struct {
	ops   chan winrtOp
	quit  chan struct{}
	done  chan struct{}
	ready chan error

	activeID   string
	activeConn uintptr // IAudioPlaybackConnection*
}

func newBackend() backend {
	w := &winrtBackend{
		ops:   make(chan winrtOp, 8),
		quit:  make(chan struct{}),
		done:  make(chan struct{}),
		ready: make(chan error, 1),
	}
	go w.loop()
	return w
}

func (w *winrtBackend) loop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(w.done)

	if err := combase.Load(); err != nil {
		w.ready <- fmt.Errorf("当前系统不支持 WinRT（combase.dll 不可用）: %w", err)
		return
	}

	hr, _, _ := procRoInitialize.Call(roInitMultithreaded)
	shouldUninit := !failed(hr)
	if failed(hr) && uint32(hr) != rpcEChangedMode {
		w.ready <- hresult("RoInitialize", hr)
		return
	}
	if shouldUninit {
		defer procRoUninitialize.Call()
	}
	w.ready <- nil

	for {
		select {
		case <-w.quit:
			w.disconnectLocked()
			return
		case op := <-w.ops:
			op.fn(w)
			close(op.done)
		}
	}
}

func (w *winrtBackend) run(fn func(w *winrtBackend)) error {
	if w.ready != nil {
		err := <-w.ready
		w.ready = nil
		if err != nil {
			return err
		}
	}
	done := make(chan struct{})
	select {
	case w.ops <- winrtOp{fn: fn, done: done}:
	case <-w.done:
		return errors.New("蓝牙音频服务已停止")
	}
	select {
	case <-done:
		return nil
	case <-w.done:
		return errors.New("蓝牙音频服务已停止")
	}
}

func (w *winrtBackend) List() ([]Device, error) {
	var devs []Device
	var err error
	if runErr := w.run(func(b *winrtBackend) {
		devs, err = b.listLocked()
	}); runErr != nil {
		return nil, runErr
	}
	return devs, err
}

func (w *winrtBackend) Connect(deviceID string) error {
	var err error
	if runErr := w.run(func(b *winrtBackend) {
		err = b.connectLocked(deviceID)
	}); runErr != nil {
		return runErr
	}
	return err
}

func (w *winrtBackend) Disconnect() error {
	var err error
	if runErr := w.run(func(b *winrtBackend) {
		b.disconnectLocked()
	}); runErr != nil {
		return runErr
	}
	return err
}

func (w *winrtBackend) Active() (string, bool) {
	var id string
	var opened bool
	_ = w.run(func(b *winrtBackend) {
		id, opened = b.activeLocked()
	})
	return id, opened
}

func (w *winrtBackend) Close() {
	select {
	case <-w.quit:
		return
	default:
		close(w.quit)
	}
	<-w.done
}

func (w *winrtBackend) listLocked() ([]Device, error) {
	aqs, err := getAudioPlaybackSelector()
	if err != nil {
		return nil, err
	}
	if aqs == "" {
		return nil, nil
	}

	devStatics, err := activateFactory("Windows.Devices.Enumeration.DeviceInformation", &iidIDeviceInformationStatics)
	if err != nil {
		return nil, err
	}
	defer release(devStatics)

	hAqs, err := makeHString(aqs)
	if err != nil {
		return nil, err
	}
	defer deleteHString(hAqs)

	var asyncOp uintptr
	// IDeviceInformationStatics::FindAllAsyncAqsFilter is vtable slot 10.
	if hr := comCall(devStatics, 10, hAqs, uintptr(unsafe.Pointer(&asyncOp))); failed(hr) {
		return nil, hresult("DeviceInformation.FindAllAsyncAqsFilter", hr)
	}
	defer release(asyncOp)

	if err := waitAsync(asyncOp, findAsyncTimeout); err != nil {
		return nil, err
	}

	var collection uintptr
	// IAsyncOperation<DeviceInformationCollection>::GetResults is vtable slot 8.
	if hr := comCall(asyncOp, 8, uintptr(unsafe.Pointer(&collection))); failed(hr) {
		return nil, hresult("FindAllAsync.GetResults", hr)
	}
	if collection == 0 {
		return nil, nil
	}
	defer release(collection)

	var count uint32
	// IVectorView<DeviceInformation>::get_Size is vtable slot 7.
	if hr := comCall(collection, 7, uintptr(unsafe.Pointer(&count))); failed(hr) {
		return nil, hresult("DeviceInformationCollection.get_Size", hr)
	}

	out := make([]Device, 0, count)
	for i := uint32(0); i < count; i++ {
		var item uintptr
		// IVectorView<DeviceInformation>::GetAt is vtable slot 6.
		if hr := comCall(collection, 6, uintptr(i), uintptr(unsafe.Pointer(&item))); failed(hr) || item == 0 {
			continue
		}
		var hID, hName uintptr
		// IDeviceInformation::get_Id (6), get_Name (7)
		_ = comCall(item, 6, uintptr(unsafe.Pointer(&hID)))
		_ = comCall(item, 7, uintptr(unsafe.Pointer(&hName)))
		id := readHString(hID)
		name := strings.TrimSpace(readHString(hName))
		deleteHString(hID)
		deleteHString(hName)
		release(item)

		if id == "" {
			continue
		}
		if name == "" {
			name = "蓝牙音频设备"
		}
		out = append(out, Device{ID: id, Name: name})
	}
	return out, nil
}

func (w *winrtBackend) connectLocked(deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return errors.New("未指定蓝牙设备")
	}
	if curID, opened := w.activeLocked(); opened && curID == deviceID {
		return nil
	}
	w.disconnectLocked()

	statics, err := activateFactory("Windows.Media.Audio.AudioPlaybackConnection", &iidIAudioPlaybackConnectionStatics)
	if err != nil {
		return err
	}
	defer release(statics)

	hID, err := makeHString(deviceID)
	if err != nil {
		return err
	}
	defer deleteHString(hID)

	var conn uintptr
	// IAudioPlaybackConnectionStatics::TryCreateFromId is vtable slot 7.
	if hr := comCall(statics, 7, hID, uintptr(unsafe.Pointer(&conn))); failed(hr) {
		return hresult("AudioPlaybackConnection.TryCreateFromId", hr)
	}
	if conn == 0 {
		return errors.New("该设备当前不支持蓝牙音频接收，请确认手机蓝牙已开启且已配对")
	}

	cleanup := true
	defer func() {
		if cleanup {
			closeWinRT(conn)
			release(conn)
		}
	}()

	// IAudioPlaybackConnection::StartAsync is vtable slot 7.
	var startOp uintptr
	if hr := comCall(conn, 7, uintptr(unsafe.Pointer(&startOp))); failed(hr) {
		return hresult("AudioPlaybackConnection.StartAsync", hr)
	}
	if startOp != 0 {
		err = waitAsync(startOp, openAsyncTimeout)
		if err == nil {
			// IAsyncAction::GetResults is vtable slot 8.
			if hr := comCall(startOp, 8); failed(hr) {
				err = hresult("StartAsync.GetResults", hr)
			}
		}
		release(startOp)
		if err != nil {
			return err
		}
	}

	// IAudioPlaybackConnection::OpenAsync is vtable slot 11.
	var openOp uintptr
	if hr := comCall(conn, 11, uintptr(unsafe.Pointer(&openOp))); failed(hr) {
		return hresult("AudioPlaybackConnection.OpenAsync", hr)
	}
	defer release(openOp)

	if err := waitAsync(openOp, openAsyncTimeout); err != nil {
		return err
	}

	var result uintptr
	// IAsyncOperation<AudioPlaybackConnectionOpenResult>::GetResults is slot 8.
	if hr := comCall(openOp, 8, uintptr(unsafe.Pointer(&result))); failed(hr) {
		return hresult("OpenAsync.GetResults", hr)
	}
	if result == 0 {
		return errors.New("建立蓝牙音频连接失败：未返回状态")
	}
	defer release(result)

	var status int32
	// IAudioPlaybackConnectionOpenResult::get_Status is vtable slot 6.
	if hr := comCall(result, 6, uintptr(unsafe.Pointer(&status))); failed(hr) {
		return hresult("OpenResult.get_Status", hr)
	}
	if status != openStatusSuccess {
		var extErr int32
		_ = comCall(result, 7, uintptr(unsafe.Pointer(&extErr)))
		return openStatusError(status, uint32(extErr))
	}

	cleanup = false
	w.activeID = deviceID
	w.activeConn = conn
	return nil
}

func (w *winrtBackend) disconnectLocked() {
	if w.activeConn != 0 {
		closeWinRT(w.activeConn)
		release(w.activeConn)
		w.activeConn = 0
	}
	w.activeID = ""
}

func (w *winrtBackend) activeLocked() (string, bool) {
	if w.activeConn == 0 {
		return "", false
	}
	var state int32
	// IAudioPlaybackConnection::get_State is vtable slot 9.
	if hr := comCall(w.activeConn, 9, uintptr(unsafe.Pointer(&state))); failed(hr) || state != connStateOpened {
		w.disconnectLocked()
		return "", false
	}
	return w.activeID, true
}

func getAudioPlaybackSelector() (string, error) {
	statics, err := activateFactory("Windows.Media.Audio.AudioPlaybackConnection", &iidIAudioPlaybackConnectionStatics)
	if err != nil {
		return "", err
	}
	defer release(statics)

	var hSelector uintptr
	// IAudioPlaybackConnectionStatics::GetDeviceSelector is vtable slot 6.
	if hr := comCall(statics, 6, uintptr(unsafe.Pointer(&hSelector))); failed(hr) {
		return "", hresult("AudioPlaybackConnection.GetDeviceSelector", hr)
	}
	defer deleteHString(hSelector)
	return readHString(hSelector), nil
}

func activateFactory(className string, iid *guid) (uintptr, error) {
	hClass, err := makeHString(className)
	if err != nil {
		return 0, err
	}
	defer deleteHString(hClass)

	var factory uintptr
	hr, _, _ := procRoGetActivationFactory.Call(
		hClass,
		uintptr(unsafe.Pointer(iid)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if failed(hr) {
		if uint32(hr) == 0x80040154 { // REGDB_E_CLASSNOTREG
			return 0, errors.New("当前 Windows 版本不支持蓝牙音频接收（需要 Windows 10 2004 及以上）")
		}
		return 0, hresult("RoGetActivationFactory("+className+")", hr)
	}
	return factory, nil
}

func waitAsync(op uintptr, timeout time.Duration) error {
	var info uintptr
	// IUnknown::QueryInterface is vtable slot 0.
	if hr := comCall(op, 0, uintptr(unsafe.Pointer(&iidIAsyncInfo)), uintptr(unsafe.Pointer(&info))); failed(hr) {
		return hresult("QueryInterface(IAsyncInfo)", hr)
	}
	defer release(info)

	deadline := time.Now().Add(timeout)
	for {
		var status int32
		// IAsyncInfo::get_Status is vtable slot 7.
		if hr := comCall(info, 7, uintptr(unsafe.Pointer(&status))); failed(hr) {
			return hresult("IAsyncInfo.get_Status", hr)
		}
		switch status {
		case asyncStatusCompleted:
			return nil
		case asyncStatusCanceled:
			return errors.New("蓝牙操作已取消")
		case asyncStatusError:
			var code int32
			// IAsyncInfo::get_ErrorCode is vtable slot 8.
			_ = comCall(info, 8, uintptr(unsafe.Pointer(&code)))
			return hresult("WinRT async", uintptr(uint32(code)))
		}
		if time.Now().After(deadline) {
			// IAsyncInfo::Cancel is vtable slot 9.
			_ = comCall(info, 9)
			return errors.New("蓝牙连接超时，请确认手机蓝牙已开启且在附近")
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func closeWinRT(obj uintptr) {
	if obj == 0 {
		return
	}
	var closable uintptr
	if hr := comCall(obj, 0, uintptr(unsafe.Pointer(&iidIClosable)), uintptr(unsafe.Pointer(&closable))); !failed(hr) && closable != 0 {
		// IClosable::Close is vtable slot 6.
		_ = comCall(closable, 6)
		release(closable)
	}
}

func openStatusError(status int32, ext uint32) error {
	switch status {
	case openStatusRequestTimedOut:
		return errors.New("连接超时，请确认手机蓝牙已开启且未休眠")
	case openStatusDeniedBySystem:
		return errors.New("连接被系统拒绝，请检查 Windows 蓝牙权限或重新配对")
	default:
		if ext != 0 {
			return fmt.Errorf("无法建立蓝牙音频连接（错误码 %#08x）", ext)
		}
		return errors.New("无法建立蓝牙音频连接")
	}
}

func makeHString(s string) (uintptr, error) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	length := uint32(len(u16) - 1)
	var h uintptr
	var ptr uintptr
	if length > 0 {
		ptr = uintptr(unsafe.Pointer(&u16[0]))
	}
	hr, _, _ := procWindowsCreateString.Call(ptr, uintptr(length), uintptr(unsafe.Pointer(&h)))
	if failed(hr) {
		return 0, hresult("WindowsCreateString", hr)
	}
	return h, nil
}

func deleteHString(h uintptr) {
	if h != 0 {
		procWindowsDeleteString.Call(h)
	}
}

func readHString(h uintptr) string {
	if h == 0 {
		return ""
	}
	var length uint32
	ptr, _, _ := procWindowsGetStringRawBuffer.Call(h, uintptr(unsafe.Pointer(&length)))
	if ptr == 0 || length == 0 {
		return ""
	}
	buf := unsafe.Slice((*uint16)(native(ptr)), length)
	return syscall.UTF16ToString(buf)
}

//go:uintptrescapes
func comCall(obj uintptr, i int, args ...uintptr) uintptr {
	vtbl := *(*uintptr)(native(obj))
	fn := *(*uintptr)(unsafe.Add(native(vtbl), i*int(unsafe.Sizeof(uintptr(0)))))
	var a [16]uintptr
	a[0] = obj
	n := copy(a[1:], args)
	r, _, _ := syscall.SyscallN(fn, a[:n+1]...)
	return r
}

func native(addr uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&addr)) }

func failed(hr uintptr) bool { return int32(uint32(hr)) < 0 }

func hresult(what string, hr uintptr) error {
	return fmt.Errorf("phoneaudio: %s 失败 (HRESULT %#08x)", what, uint32(hr))
}

func release(obj uintptr) {
	if obj != 0 {
		comCall(obj, 2)
	}
}
