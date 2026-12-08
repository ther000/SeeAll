//go:build !windows

package gamepad

func scanXInput() []controller {
	return nil
}
