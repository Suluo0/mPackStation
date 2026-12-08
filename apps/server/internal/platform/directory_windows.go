package platform

import (
	"context"

	"golang.org/x/sys/windows"
)

func openDirectory(_ context.Context, dir string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	// ShellExecute reports dispatch failures directly. No cmd.exe, quoting
	// conventions or explorer exit-code guesses are involved.
	return windows.ShellExecute(0, verb, path, nil, nil, windows.SW_SHOWNORMAL)
}
