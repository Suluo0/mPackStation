//go:build windows

package launcher

import (
	"errors"
	"fmt"
	"math"

	"golang.org/x/sys/windows"
)

// The verified stop uses a distinct process exit code. The observer and
// persisted exit proof can then distinguish it from a Java crash (often 1).
const gameStopCode = 0x4d505354 // MPST

func IsGameStop(code int) bool { return code == gameStopCode }

// InspectGame uses the same process handle for identity, liveness and termination.
// PID reuse between OpenProcess and TerminateProcess cannot change that handle.
func InspectGame(identity GameIdentity, stop bool) (bool, error) {
	if identity.Created == 0 || identity.PID <= 0 || uint64(identity.PID) > math.MaxUint32 {
		return false, fmt.Errorf("invalid game identity")
	}
	access := uint32(windows.PROCESS_QUERY_LIMITED_INFORMATION | windows.SYNCHRONIZE)
	if stop {
		access |= windows.PROCESS_TERMINATE
	}
	process, err := windows.OpenProcess(access, false, uint32(identity.PID))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return false, nil // The recorded PID is no longer assigned.
	}
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(process)
	var created, exited, kernel, user windows.Filetime
	if err := windows.GetProcessTimes(process, &created, &exited, &kernel, &user); err != nil {
		return false, err
	}
	if uint64(created.HighDateTime)<<32|uint64(created.LowDateTime) != identity.Created {
		return false, nil // This is another process with the same number.
	}
	state, err := windows.WaitForSingleObject(process, 0)
	if err != nil {
		return false, err
	}
	switch state {
	case windows.WAIT_OBJECT_0:
		return false, nil
	case uint32(windows.WAIT_TIMEOUT):
	default:
		return false, fmt.Errorf("unexpected game process wait state: %d", state)
	}
	if stop {
		if err := windows.TerminateProcess(process, gameStopCode); err != nil {
			// The process may have closed normally after the wait; verify that
			// on the same handle before treating the stop request as satisfied.
			state, waitErr := windows.WaitForSingleObject(process, 0)
			if waitErr == nil && state == windows.WAIT_OBJECT_0 {
				return false, nil
			}
			return false, err
		}
	}
	return true, nil
}
