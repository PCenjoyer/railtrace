package journal

import (
	"os"
	"syscall"
)

func openExclusive(path string) (*os.File, error) {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// With no sharing flags Windows enforces ownership for the handle's
	// lifetime, including automatic release if the process crashes.
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open exclusive", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}
