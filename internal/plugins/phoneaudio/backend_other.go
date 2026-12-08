//go:build !windows

package phoneaudio

import "errors"

type noopBackend struct{}

func newBackend() backend { return noopBackend{} }

func (noopBackend) List() ([]Device, error) {
	return nil, errors.New("蓝牙音频接收仅支持 Windows 10 2004 及以上")
}

func (noopBackend) Connect(string) error {
	return errors.New("蓝牙音频接收仅支持 Windows 10 2004 及以上")
}

func (noopBackend) Disconnect() error { return nil }

func (noopBackend) Active() (string, bool) { return "", false }

func (noopBackend) Close() {}
