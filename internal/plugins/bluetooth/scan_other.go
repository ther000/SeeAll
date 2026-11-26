//go:build !windows

package bluetooth

func scanDevices() ([]Device, error) {
	return nil, nil
}
