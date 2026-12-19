package resourcefs

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

func renameDirectoryNoReplace(parent *os.File, source, target string) error {
	root := windows.Handle(parent.Fd())
	sourceName, err := windows.NewNTUnicodeString(source)
	if err != nil {
		return err
	}
	attrs := windows.OBJECT_ATTRIBUTES{
		RootDirectory: root,
		ObjectName:    sourceName,
		Attributes:    windows.OBJ_CASE_INSENSITIVE | windows.OBJ_DONT_REPARSE,
	}
	attrs.Length = uint32(unsafe.Sizeof(attrs))
	var staged windows.Handle
	var status windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&staged, windows.DELETE|windows.SYNCHRONIZE, &attrs, &status, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_DIRECTORY_FILE|windows.FILE_OPEN_FOR_BACKUP_INTENT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0)
	if err != nil {
		return directoryRenameError(err)
	}
	defer windows.CloseHandle(staged)

	// FILE_RENAME_INFORMATION is relative to the pinned parent handle. A
	// zero ReplaceIfExists refuses both an existing file and a directory.
	var info struct {
		ReplaceIfExists byte
		RootDirectory   windows.Handle
		FileNameLength  uint32
		FileName        [256]uint16
	}
	name, err := windows.UTF16FromString(target)
	if err != nil || len(name) > len(info.FileName) {
		return ErrPath
	}
	info.RootDirectory = root
	info.FileNameLength = uint32((len(name) - 1) * 2)
	copy(info.FileName[:], name)
	// The native minimum includes alignment after the first UTF-16 unit.
	// Pass the whole zero-initialized buffer even for one-character names.
	// FileNameLength still describes only the name, excluding its terminator.
	size := uint32(unsafe.Sizeof(info))
	return directoryRenameError(windows.NtSetInformationFile(staged, &status, (*byte)(unsafe.Pointer(&info)), size, windows.FileRenameInformation))
}

func directoryRenameError(err error) error {
	if status, ok := err.(windows.NTStatus); ok {
		return status.Errno()
	}
	return err
}
