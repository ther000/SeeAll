//go:build windows

package bluetooth

import (
	"encoding/binary"
	"fmt"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	ws2          = syscall.NewLazyDLL("ws2_32.dll")
	pWSAStartup  = ws2.NewProc("WSAStartup")
	pSocket      = ws2.NewProc("socket")
	pConnect     = ws2.NewProc("connect")
	pSend        = ws2.NewProc("send")
	pRecv        = ws2.NewProc("recv")
	pSetSockOpt  = ws2.NewProc("setsockopt")
	pCloseSocket = ws2.NewProc("closesocket")

	wsaInitOnce sync.Once
	wsaInitErr  error
)

const (
	afBth          = 32
	sockStream     = 1
	bthProtoRFCOMM = 3
	solSocket      = 0xFFFF
	soSndTimeo     = 0x1005
	soRcvTimeo     = 0x1006
)

func ensureWSA() error {
	wsaInitOnce.Do(func() {
		var wsaData [512]byte
		r, _, _ := pWSAStartup.Call(0x0202, uintptr(unsafe.Pointer(&wsaData[0])))
		if r != 0 {
			wsaInitErr = fmt.Errorf("WSAStartup: %d", r)
		}
	})
	return wsaInitErr
}

// packTlspSockaddr builds a 30-byte packed Windows SOCKADDR_BTH targeting the
// OPPO/OnePlus/realme Tlsp RFCOMM service UUID (0000079A-D102-11E1-9B23-00025B00A5A5)
// with port=0 so Winsock resolves the RFCOMM channel dynamically via SDP.
func packTlspSockaddr(btAddr uint64) [30]byte {
	var b [30]byte
	binary.LittleEndian.PutUint16(b[0:2], afBth)
	binary.LittleEndian.PutUint64(b[2:10], btAddr)
	binary.LittleEndian.PutUint32(b[10:14], 0x0000079A)
	binary.LittleEndian.PutUint16(b[14:16], 0xD102)
	binary.LittleEndian.PutUint16(b[16:18], 0x11E1)
	copy(b[18:26], []byte{0x9B, 0x23, 0x00, 0x02, 0x5B, 0x00, 0xA5, 0xA5})
	binary.LittleEndian.PutUint32(b[26:30], 0)
	return b
}

// queryOPOTlspBattery opens a short-lived RFCOMM connection to the headset's
// Tlsp control channel, queries per-earbud battery levels, and closes the
// socket immediately so companion apps (HeyMelody) are never locked out.
func queryOPOTlspBattery(btAddr uint64) (SplitBattery, error) {
	if btAddr == 0 {
		return SplitBattery{}, fmt.Errorf("empty bluetooth address")
	}
	if err := ensureWSA(); err != nil {
		return SplitBattery{}, err
	}
	sock, _, callErr := pSocket.Call(afBth, sockStream, bthProtoRFCOMM)
	if sock == ^uintptr(0) {
		return SplitBattery{}, fmt.Errorf("socket(AF_BTH): %v", callErr)
	}
	var closeOnce sync.Once
	closeSock := func() {
		closeOnce.Do(func() { pCloseSocket.Call(sock) })
	}
	defer closeSock()

	// Windows AF_BTH SDP resolution (port=0) requires blocking connect(); bound
	// it with a timer that closes the socket to cancel a stalled dial.
	addr := packTlspSockaddr(btAddr)
	done := make(chan error, 1)
	go func() {
		rc, _, err := pConnect.Call(sock, uintptr(unsafe.Pointer(&addr[0])), uintptr(len(addr)))
		if int(int32(rc)) != 0 {
			done <- fmt.Errorf("rfcomm connect: %v", err)
			return
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			return SplitBattery{}, err
		}
	case <-time.After(5 * time.Second):
		closeSock()
		return SplitBattery{}, fmt.Errorf("rfcomm connect timeout")
	}

	toMs := uint32(1500)
	pSetSockOpt.Call(sock, solSocket, soSndTimeo, uintptr(unsafe.Pointer(&toMs)), 4)
	pSetSockOpt.Call(sock, solSocket, soRcvTimeo, uintptr(unsafe.Pointer(&toMs)), 4)

	if err := sendAll(sock, opoHelloFrame); err != nil {
		return SplitBattery{}, fmt.Errorf("send hello: %w", err)
	}
	var scratch [256]byte
	// Read hello ACK (best effort; some firmwares skip or batch it).
	_, _, _ = pRecv.Call(sock, uintptr(unsafe.Pointer(&scratch[0])), uintptr(len(scratch)), 0)

	if err := sendAll(sock, opoBatteryQueryFrame); err != nil {
		return SplitBattery{}, fmt.Errorf("send battery query: %w", err)
	}

	// RFCOMM is a byte stream; accumulate up to 4 chunks until a complete
	// 0x06/0x81 battery response frame arrives.
	var stream []byte
	for attempt := 0; attempt < 4; attempt++ {
		n, _, _ := pRecv.Call(sock, uintptr(unsafe.Pointer(&scratch[0])), uintptr(len(scratch)), 0)
		ni := int(int32(n))
		if ni <= 0 {
			break
		}
		stream = append(stream, scratch[:ni]...)
		if sb, ok := parseOPOBatteryStream(stream); ok {
			return sb, nil
		}
		shortMs := uint32(300)
		pSetSockOpt.Call(sock, solSocket, soRcvTimeo, uintptr(unsafe.Pointer(&shortMs)), 4)
	}
	return SplitBattery{}, fmt.Errorf("no valid OPO battery frame (%d bytes)", len(stream))
}

func sendAll(sock uintptr, data []byte) error {
	for len(data) > 0 {
		n, _, callErr := pSend.Call(sock, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 0)
		ni := int(int32(n))
		if ni <= 0 {
			return fmt.Errorf("send: %v", callErr)
		}
		data = data[ni:]
	}
	return nil
}
