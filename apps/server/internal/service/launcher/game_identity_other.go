//go:build !windows

package launcher

import "errors"

func IsGameStop(_ int) bool { return false }

func InspectGame(_ GameIdentity, _ bool) (bool, error) {
	return false, errors.New("game process identity verification unavailable on this platform")
}
