package ortapi

import (
	"fmt"
	"unsafe"
)

// Tensor wraps an OrtValue holding a tensor - either one created from Go data
// via NewFloat32Tensor (an input) or one returned by Session.Run (an output).
type Tensor struct {
	runtime *Runtime
	ptr     OrtValue
}

// NewFloat32Tensor creates a tensor from data using CPU memory, wrapping the
// slice without copying - data must stay alive and unmodified for the
// lifetime of the returned Tensor (and of any Run call it's passed to).
func (r *Runtime) NewFloat32Tensor(data []float32, shape []int64) (*Tensor, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("ortapi: tensor data must not be empty")
	}
	var shapePtr *int64
	if len(shape) > 0 {
		shapePtr = &shape[0]
	}
	var ptr OrtValue
	status := r.funcs.createTensorWithDataAsOrtValue(
		r.cpuMemory,
		unsafe.Pointer(&data[0]),
		uintptr(len(data))*4, // float32 = 4 bytes
		shapePtr, uintptr(len(shape)),
		TensorElementDataTypeFloat,
		&ptr,
	)
	if err := r.funcs.check(status); err != nil {
		return nil, fmt.Errorf("ortapi: create float32 tensor: %w", err)
	}
	return &Tensor{runtime: r, ptr: ptr}, nil
}

// Shape returns the tensor's dimensions, e.g. [1, 3, 960, 960].
func (t *Tensor) Shape() ([]int64, error) {
	f := t.runtime.funcs
	var info OrtTensorTypeAndShapeInfo
	if err := f.check(f.getTensorTypeAndShape(t.ptr, &info)); err != nil {
		return nil, fmt.Errorf("ortapi: get tensor type/shape: %w", err)
	}
	defer f.releaseTensorTypeAndShapeInfo(info)

	var dimCount uintptr
	if err := f.check(f.getDimensionsCount(info, &dimCount)); err != nil {
		return nil, fmt.Errorf("ortapi: get dimensions count: %w", err)
	}
	dims := make([]int64, dimCount)
	if dimCount > 0 {
		if err := f.check(f.getDimensions(info, &dims[0], dimCount)); err != nil {
			return nil, fmt.Errorf("ortapi: get dimensions: %w", err)
		}
	}
	return dims, nil
}

// Float32Data copies out the tensor's underlying data as []float32. The
// caller is responsible for knowing the tensor's element type matches (this
// package only produces/consumes float32 tensors - PP-OCRv5's det/rec models
// are float32 end to end).
func (t *Tensor) Float32Data() ([]float32, error) {
	shape, err := t.Shape()
	if err != nil {
		return nil, err
	}
	count := int64(1)
	for _, d := range shape {
		count *= d
	}

	f := t.runtime.funcs
	var dataPtr unsafe.Pointer
	if err := f.check(f.getTensorMutableData(t.ptr, &dataPtr)); err != nil {
		return nil, fmt.Errorf("ortapi: get tensor data: %w", err)
	}

	src := unsafe.Slice((*float32)(dataPtr), count)
	out := make([]float32, count)
	copy(out, src)
	return out, nil
}

// Close releases the underlying OrtValue. Safe to call multiple times.
func (t *Tensor) Close() {
	if t.ptr != 0 {
		t.runtime.funcs.releaseValue(t.ptr)
		t.ptr = 0
	}
}
