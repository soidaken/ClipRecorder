package ortapi

import (
	"fmt"
	"runtime"
	"unicode/utf16"
	"unsafe"
)

// Runtime owns a loaded ONNX Runtime library, one OrtEnv, and the default CPU
// allocator/memory-info needed to create tensors and sessions against it.
// Create one Runtime per loaded library; multiple Sessions may share it.
type Runtime struct {
	funcs *Funcs

	env       OrtEnv
	allocator OrtAllocator
	cpuMemory OrtMemoryInfo
}

// NewRuntime loads the ONNX Runtime shared library at libPath and creates an
// environment + default CPU allocator/memory-info ready for session creation.
func NewRuntime(libPath, logID string) (*Runtime, error) {
	funcs, err := Load(libPath)
	if err != nil {
		return nil, err
	}

	logIDBytes := append([]byte(logID), 0)
	var env OrtEnv
	if err := funcs.check(funcs.createEnv(LoggingLevelWarning, &logIDBytes[0], &env)); err != nil {
		return nil, fmt.Errorf("ortapi: create env: %w", err)
	}

	var alloc OrtAllocator
	if err := funcs.check(funcs.getAllocatorWithDefaultOptions(&alloc)); err != nil {
		funcs.releaseEnv(env)
		return nil, fmt.Errorf("ortapi: get default allocator: %w", err)
	}

	var memInfo OrtMemoryInfo
	if err := funcs.check(funcs.createCpuMemoryInfo(AllocatorTypeDevice, MemTypeCPU, &memInfo)); err != nil {
		funcs.releaseEnv(env)
		return nil, fmt.Errorf("ortapi: create CPU memory info: %w", err)
	}

	return &Runtime{funcs: funcs, env: env, allocator: alloc, cpuMemory: memInfo}, nil
}

// Close releases the environment and CPU memory info. Sessions and Tensors
// created from this Runtime must be closed first - Close does not cascade.
func (r *Runtime) Close() {
	if r.cpuMemory != 0 {
		r.funcs.releaseMemoryInfo(r.cpuMemory)
		r.cpuMemory = 0
	}
	if r.env != 0 {
		r.funcs.releaseEnv(r.env)
		r.env = 0
	}
}

// Session is a loaded model bound to one Runtime, ready to run inference.
type Session struct {
	runtime *Runtime
	ptr     OrtSession

	inputNames  []string
	outputNames []string
}

// NewSession loads the ONNX model at modelPath into a new inference session.
// intraOpNumThreads <= 0 leaves ONNX Runtime's default thread count in place.
func (r *Runtime) NewSession(modelPath string, intraOpNumThreads int) (*Session, error) {
	var opts OrtSessionOptions
	if err := r.funcs.check(r.funcs.createSessionOptions(&opts)); err != nil {
		return nil, fmt.Errorf("ortapi: create session options: %w", err)
	}
	defer r.funcs.releaseSessionOptions(opts)

	if intraOpNumThreads > 0 {
		if err := r.funcs.check(r.funcs.setIntraOpNumThreads(opts, int32(intraOpNumThreads))); err != nil {
			return nil, fmt.Errorf("ortapi: set intra-op num threads: %w", err)
		}
	}

	pathBytes := append([]byte(modelPath), 0)
	if runtime.GOOS == "windows" {
		pathBytes = nil
		for _, c := range utf16.Encode([]rune(modelPath)) {
			pathBytes = append(pathBytes, byte(c), byte(c>>8))
		}
		pathBytes = append(pathBytes, 0, 0)
	}
	var sessPtr OrtSession
	if err := r.funcs.check(r.funcs.createSession(r.env, &pathBytes[0], opts, &sessPtr)); err != nil {
		return nil, fmt.Errorf("ortapi: create session for %s: %w", modelPath, err)
	}

	s := &Session{runtime: r, ptr: sessPtr}
	if err := s.loadIONames(); err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

func (s *Session) loadIONames() error {
	f := s.runtime.funcs

	var inCount uintptr
	if err := f.check(f.sessionGetInputCount(s.ptr, &inCount)); err != nil {
		return fmt.Errorf("ortapi: session input count: %w", err)
	}
	s.inputNames = make([]string, inCount)
	for i := uintptr(0); i < inCount; i++ {
		var namePtr *byte
		if err := f.check(f.sessionGetInputName(s.ptr, i, s.runtime.allocator, &namePtr)); err != nil {
			return fmt.Errorf("ortapi: session input name %d: %w", i, err)
		}
		s.inputNames[i] = cString(uintptr(unsafe.Pointer(namePtr)))
		f.allocatorFree(s.runtime.allocator, unsafe.Pointer(namePtr)) //nolint:errcheck
	}

	var outCount uintptr
	if err := f.check(f.sessionGetOutputCount(s.ptr, &outCount)); err != nil {
		return fmt.Errorf("ortapi: session output count: %w", err)
	}
	s.outputNames = make([]string, outCount)
	for i := uintptr(0); i < outCount; i++ {
		var namePtr *byte
		if err := f.check(f.sessionGetOutputName(s.ptr, i, s.runtime.allocator, &namePtr)); err != nil {
			return fmt.Errorf("ortapi: session output name %d: %w", i, err)
		}
		s.outputNames[i] = cString(uintptr(unsafe.Pointer(namePtr)))
		f.allocatorFree(s.runtime.allocator, unsafe.Pointer(namePtr)) //nolint:errcheck
	}
	return nil
}

// InputNames returns the model's input tensor names, in model-declared order.
func (s *Session) InputNames() []string { return s.inputNames }

// OutputNames returns the model's output tensor names, in model-declared order.
func (s *Session) OutputNames() []string { return s.outputNames }

// Run executes the model. inputs must have one entry per name in InputNames.
// The returned map has one entry per name in OutputNames; callers must Close
// every returned Tensor.
func (s *Session) Run(inputs map[string]*Tensor) (map[string]*Tensor, error) {
	f := s.runtime.funcs

	inNames := make([]*byte, len(s.inputNames))
	inValues := make([]OrtValue, len(s.inputNames))
	for i, name := range s.inputNames {
		t, ok := inputs[name]
		if !ok {
			return nil, fmt.Errorf("ortapi: run: missing input %q", name)
		}
		nb := append([]byte(name), 0)
		inNames[i] = &nb[0]
		inValues[i] = t.ptr
	}

	outNames := make([]*byte, len(s.outputNames))
	for i, name := range s.outputNames {
		nb := append([]byte(name), 0)
		outNames[i] = &nb[0]
	}
	outValues := make([]OrtValue, len(s.outputNames))

	status := f.run(s.ptr, 0,
		&inNames[0], &inValues[0], uintptr(len(inValues)),
		&outNames[0], uintptr(len(outValues)), &outValues[0])
	if err := f.check(status); err != nil {
		return nil, fmt.Errorf("ortapi: run: %w", err)
	}

	out := make(map[string]*Tensor, len(s.outputNames))
	for i, name := range s.outputNames {
		out[name] = &Tensor{runtime: s.runtime, ptr: outValues[i]}
	}
	return out, nil
}

// Close releases the session. Safe to call multiple times.
func (s *Session) Close() {
	if s.ptr != 0 {
		s.runtime.funcs.releaseSession(s.ptr)
		s.ptr = 0
	}
}
