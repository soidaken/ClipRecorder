package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

// Ask the existing desktop Explorer to execute the shell verb with
// its user token and environment. Creating Shell.Application alone doesn't
// delegate execution to Explorer.
func launchThroughExplorer(path string, asAdmin bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := ole.CoInitializeEx(0, ole.COINIT_APARTMENTTHREADED); err != nil {
		var status *ole.OleError
		if !errors.As(err, &status) || status.Code() != 1 { // S_FALSE also requires CoUninitialize.
			return err
		}
	}
	defer ole.CoUninitialize()

	shell, err := oleutil.CreateObject("Shell.Application")
	if err != nil {
		return err
	}
	defer shell.Release()
	dispatch, err := shell.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return err
	}
	defer dispatch.Release()

	windows, err := explorerDispatch(dispatch, oleutil.CallMethod, "Windows")
	if err != nil {
		return err
	}
	defer windows.Clear()
	const shellWindowDesktop, needDispatch = int32(8), int32(1)
	var location, root ole.VARIANT
	var hwnd int32
	desktop, err := explorerDispatch(windows.ToIDispatch(), oleutil.CallMethod, "FindWindowSW", &location, &root, shellWindowDesktop, &hwnd, needDispatch)
	if err != nil {
		return err
	}
	defer desktop.Clear()
	view, err := explorerDispatch(desktop.ToIDispatch(), oleutil.GetProperty, "Document")
	if err != nil {
		return err
	}
	defer view.Clear()
	explorer, err := explorerDispatch(view.ToIDispatch(), oleutil.GetProperty, "Application")
	if err != nil {
		return err
	}
	defer explorer.Clear()

	// An EXE uses its folder just as in Explorer. A shortcut's configured
	// working directory and an AppsFolder entry are resolved by the shell.
	dir := ""
	if filepath.IsAbs(path) && strings.EqualFold(filepath.Ext(path), ".exe") {
		dir = filepath.Dir(path)
	}
	verb := ""
	if asAdmin {
		verb = "runas"
	}
	result, err := oleutil.CallMethod(explorer.ToIDispatch(), "ShellExecute", path, "", dir, verb, int32(1))
	if result != nil {
		result.Clear()
	}
	return err
}

func explorerDispatch(object *ole.IDispatch, call func(*ole.IDispatch, string, ...interface{}) (*ole.VARIANT, error), member string, args ...interface{}) (*ole.VARIANT, error) {
	value, err := call(object, member, args...)
	if err == nil && value != nil && value.ToIDispatch() != nil {
		return value, nil
	}
	if value != nil {
		value.Clear()
	}
	if err != nil {
		return nil, fmt.Errorf("Explorer %s: %w", member, err)
	}
	return nil, fmt.Errorf("Explorer %s unavailable", member)
}
