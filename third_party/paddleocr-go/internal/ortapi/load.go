package ortapi

import (
	"fmt"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Funcs holds cached, typed function pointers for the subset of the ONNX
// Runtime C API this package needs. Obtained once via Load and reused for the
// lifetime of a loaded library.
type Funcs struct {
	libraryHandle uintptr

	createStatus    func(OrtErrorCode, *byte) OrtStatus
	getErrorCode    func(OrtStatus) OrtErrorCode
	getErrorMessage func(OrtStatus) uintptr // returns a C string pointer
	releaseStatus   func(OrtStatus)

	createEnv  func(OrtLoggingLevel, *byte, *OrtEnv) OrtStatus
	releaseEnv func(OrtEnv)

	createSessionOptions  func(*OrtSessionOptions) OrtStatus
	setIntraOpNumThreads  func(OrtSessionOptions, int32) OrtStatus
	releaseSessionOptions func(OrtSessionOptions)

	createSession         func(OrtEnv, *byte, OrtSessionOptions, *OrtSession) OrtStatus
	sessionGetInputCount  func(OrtSession, *uintptr) OrtStatus
	sessionGetOutputCount func(OrtSession, *uintptr) OrtStatus
	sessionGetInputName   func(OrtSession, uintptr, OrtAllocator, **byte) OrtStatus
	sessionGetOutputName  func(OrtSession, uintptr, OrtAllocator, **byte) OrtStatus
	run                   func(OrtSession, uintptr, **byte, *OrtValue, uintptr, **byte, uintptr, *OrtValue) OrtStatus
	releaseSession        func(OrtSession)

	getAllocatorWithDefaultOptions func(*OrtAllocator) OrtStatus
	allocatorFree                  func(OrtAllocator, unsafe.Pointer) OrtStatus

	createCpuMemoryInfo func(OrtAllocatorType, OrtMemType, *OrtMemoryInfo) OrtStatus
	releaseMemoryInfo   func(OrtMemoryInfo)

	createTensorWithDataAsOrtValue func(OrtMemoryInfo, unsafe.Pointer, uintptr, *int64, uintptr, ONNXTensorElementDataType, *OrtValue) OrtStatus
	getTensorMutableData           func(OrtValue, *unsafe.Pointer) OrtStatus
	getTensorTypeAndShape          func(OrtValue, *OrtTensorTypeAndShapeInfo) OrtStatus
	getDimensionsCount             func(OrtTensorTypeAndShapeInfo, *uintptr) OrtStatus
	getDimensions                  func(OrtTensorTypeAndShapeInfo, *int64, uintptr) OrtStatus
	releaseTensorTypeAndShapeInfo  func(OrtTensorTypeAndShapeInfo)
	releaseValue                   func(OrtValue)
}

// Load loads the ONNX Runtime shared library at libPath (no cgo, no C
// compiler - dlopen on Linux/macOS, LoadLibrary on Windows, see loadLibrary's
// per-platform implementations) and resolves the C API function pointers for
// apiVersion.
func Load(libPath string) (*Funcs, error) {
	handle, err := loadLibrary(libPath)
	if err != nil {
		return nil, fmt.Errorf("ortapi: load %s: %w", libPath, err)
	}

	var getAPIBase func() *APIBase
	purego.RegisterLibFunc(&getAPIBase, handle, "OrtGetApiBase")
	base := getAPIBase()
	if base == nil {
		return nil, fmt.Errorf("ortapi: OrtGetApiBase returned nil")
	}

	var getAPI func(uint32) unsafe.Pointer
	purego.RegisterFunc(&getAPI, base.GetAPI)
	apiPtr := getAPI(apiVersion)
	if apiPtr == nil {
		return nil, fmt.Errorf("ortapi: GetApi(%d) returned nil - library too old for this API version", apiVersion)
	}
	a := (*api)(apiPtr)

	f := &Funcs{libraryHandle: handle}
	purego.RegisterFunc(&f.createStatus, a.CreateStatus)
	purego.RegisterFunc(&f.getErrorCode, a.GetErrorCode)
	purego.RegisterFunc(&f.getErrorMessage, a.GetErrorMessage)
	purego.RegisterFunc(&f.releaseStatus, a.ReleaseStatus)

	purego.RegisterFunc(&f.createEnv, a.CreateEnv)
	purego.RegisterFunc(&f.releaseEnv, a.ReleaseEnv)

	purego.RegisterFunc(&f.createSessionOptions, a.CreateSessionOptions)
	purego.RegisterFunc(&f.setIntraOpNumThreads, a.SetIntraOpNumThreads)
	purego.RegisterFunc(&f.releaseSessionOptions, a.ReleaseSessionOptions)

	purego.RegisterFunc(&f.createSession, a.CreateSession)
	purego.RegisterFunc(&f.sessionGetInputCount, a.SessionGetInputCount)
	purego.RegisterFunc(&f.sessionGetOutputCount, a.SessionGetOutputCount)
	purego.RegisterFunc(&f.sessionGetInputName, a.SessionGetInputName)
	purego.RegisterFunc(&f.sessionGetOutputName, a.SessionGetOutputName)
	purego.RegisterFunc(&f.run, a.Run)
	purego.RegisterFunc(&f.releaseSession, a.ReleaseSession)

	purego.RegisterFunc(&f.getAllocatorWithDefaultOptions, a.GetAllocatorWithDefaultOptions)
	purego.RegisterFunc(&f.allocatorFree, a.AllocatorFree)

	purego.RegisterFunc(&f.createCpuMemoryInfo, a.CreateCpuMemoryInfo)
	purego.RegisterFunc(&f.releaseMemoryInfo, a.ReleaseMemoryInfo)

	purego.RegisterFunc(&f.createTensorWithDataAsOrtValue, a.CreateTensorWithDataAsOrtValue)
	purego.RegisterFunc(&f.getTensorMutableData, a.GetTensorMutableData)
	purego.RegisterFunc(&f.getTensorTypeAndShape, a.GetTensorTypeAndShape)
	purego.RegisterFunc(&f.getDimensionsCount, a.GetDimensionsCount)
	purego.RegisterFunc(&f.getDimensions, a.GetDimensions)
	purego.RegisterFunc(&f.releaseTensorTypeAndShapeInfo, a.ReleaseTensorTypeAndShapeInfo)
	purego.RegisterFunc(&f.releaseValue, a.ReleaseValue)

	return f, nil
}

// check converts a non-zero OrtStatus into a Go error (releasing the status),
// or returns nil for a zero (success) status. Every *_test.go and higher-level
// caller in this package funnels errors through this so C-API failures never
// surface as an unexplained nil/garbage value.
func (f *Funcs) check(status OrtStatus) error {
	if status == 0 {
		return nil
	}
	code := f.getErrorCode(status)
	msgPtr := f.getErrorMessage(status)
	msg := cString(msgPtr)
	f.releaseStatus(status)
	return fmt.Errorf("ortapi: onnxruntime error (code %d): %s", code, msg)
}

// cString reads a NUL-terminated C string at ptr. Returns "" for ptr == 0.
//
// ptr is a C-heap address, never a Go pointer, so converting it back to
// unsafe.Pointer here is sound even though `go vet`'s unsafeptr check (not
// part of `go test`'s default vet subset, only a plain `go vet ./...` run)
// cannot prove that - it has no way to know an arbitrary uintptr parameter
// came from C rather than pointer arithmetic on Go memory. This pattern is
// inherent to any cgo-free FFI binding; purego's own function-pointer fields
// are uintptr for the same reason.
func cString(ptr uintptr) string {
	if ptr == 0 {
		return ""
	}
	// A single bound is needed to build a Go slice header over C-owned memory;
	// pick something far larger than any string this package actually reads
	// (error messages, tensor/model names) and stop at the first NUL.
	const maxLen = 1 << 16
	b := unsafe.Slice((*byte)(unsafe.Pointer(ptr)), maxLen)
	n := 0
	for n < maxLen && b[n] != 0 {
		n++
	}
	return string(b[:n])
}
