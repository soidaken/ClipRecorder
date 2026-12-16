//go:build !windows

package ortapi

import "github.com/ebitengine/purego"

// loadLibrary opens the shared library via dlopen. purego.Dlopen is only
// available on Linux/macOS/BSD (see purego's own dlfcn.go doc comment) -
// Windows has no dlopen concept and uses load_windows.go instead.
func loadLibrary(path string) (uintptr, error) {
	return purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
}
