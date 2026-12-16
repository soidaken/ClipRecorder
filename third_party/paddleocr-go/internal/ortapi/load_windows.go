//go:build windows

package ortapi

import "golang.org/x/sys/windows"

// loadLibrary opens the DLL via LoadLibrary. Windows has no dlopen - purego
// itself documents this (see its Dlopen doc comment) and points callers at
// golang.org/x/sys/windows for loading; everything downstream (RegisterFunc/
// RegisterLibFunc, i.e. actually calling into the library once loaded) is
// already cross-platform in purego given a valid handle, so only this
// open step needs a separate implementation per OS.
func loadLibrary(path string) (uintptr, error) {
	h, err := windows.LoadLibrary(path)
	if err != nil {
		return 0, err
	}
	return uintptr(h), nil
}
