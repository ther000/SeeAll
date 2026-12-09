//go:build !windows

package bluetooth

import "errors"

func queryOPOTlspBattery(uint64) (SplitBattery, error) {
	return SplitBattery{}, errors.New("unsupported platform")
}
