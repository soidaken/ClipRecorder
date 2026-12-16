// Package ortapi is a minimal, purego-based (no cgo) binding to the subset of
// the ONNX Runtime C API needed to load a model and run inference. Field order
// below mirrors the real OrtApi struct from onnxruntime_c_api.h for
// ORT_API_VERSION 23 (verified against
// https://github.com/microsoft/onnxruntime/blob/v1.23.0/include/onnxruntime/core/session/onnxruntime_c_api.h);
// getting this order wrong is a silent crash, not a compile error, so do not
// reorder or insert fields without re-checking against that header.
package ortapi

// Opaque native handles. Each is a raw pointer value returned by the C API;
// Go never dereferences them directly, only passes them back into API calls.
type (
	OrtStatus                 uintptr
	OrtEnv                    uintptr
	OrtSession                uintptr
	OrtSessionOptions         uintptr
	OrtValue                  uintptr
	OrtAllocator              uintptr
	OrtMemoryInfo             uintptr
	OrtTensorTypeAndShapeInfo uintptr
)

// OrtErrorCode mirrors the C enum OrtErrorCode.
type OrtErrorCode int32

// OrtLoggingLevel mirrors the C enum OrtLoggingLevel.
type OrtLoggingLevel int32

const (
	LoggingLevelVerbose OrtLoggingLevel = 0
	LoggingLevelInfo    OrtLoggingLevel = 1
	LoggingLevelWarning OrtLoggingLevel = 2
	LoggingLevelError   OrtLoggingLevel = 3
	LoggingLevelFatal   OrtLoggingLevel = 4
)

// ONNXTensorElementDataType mirrors the C enum, values needed by this package.
type ONNXTensorElementDataType int32

const (
	TensorElementDataTypeFloat ONNXTensorElementDataType = 1
	TensorElementDataTypeInt64 ONNXTensorElementDataType = 7
)

// OrtAllocatorType / OrtMemType mirror the C enums; these are the values
// CreateCpuMemoryInfo needs (device allocator, CPU memory).
type (
	OrtAllocatorType int32
	OrtMemType       int32
)

const (
	AllocatorTypeDevice OrtAllocatorType = 0
	MemTypeCPU          OrtMemType       = 0
)

// APIBase mirrors struct OrtApiBase: the two-function entry point returned by
// the exported OrtGetApiBase symbol.
type APIBase struct {
	GetAPI           uintptr // const OrtApi*(*)(uint32_t version)
	GetVersionString uintptr // const char*(*)()
}

// apiVersion is the ORT_API_VERSION this binding targets. GetApi(apiVersion)
// is guaranteed by ONNX Runtime to return an ABI-stable struct for that
// version even from newer runtime releases (fields are only ever appended,
// never reordered or removed), so this does not need to track every ORT
// release - only the version actually pinned in ocr_assets.go on the
// allodswg side.
const apiVersion = 23

// api mirrors struct OrtApi, truncated to the last field this package uses
// (ReleaseAllocator, index 132). Truncating is safe: this is read via pointer
// arithmetic into memory that is actually a much larger C struct, and nothing
// past the declared fields is ever read. The trailing "// N" comment is the
// 0-based field index, kept for cross-checking against the header.
type api struct {
	CreateStatus                             uintptr // 0
	GetErrorCode                             uintptr // 1
	GetErrorMessage                          uintptr // 2
	CreateEnv                                uintptr // 3
	CreateEnvWithCustomLogger                uintptr // 4
	EnableTelemetryEvents                    uintptr // 5
	DisableTelemetryEvents                   uintptr // 6
	CreateSession                            uintptr // 7
	CreateSessionFromArray                   uintptr // 8
	Run                                      uintptr // 9
	CreateSessionOptions                     uintptr // 10
	SetOptimizedModelFilePath                uintptr // 11
	CloneSessionOptions                      uintptr // 12
	SetSessionExecutionMode                  uintptr // 13
	EnableProfiling                          uintptr // 14
	DisableProfiling                         uintptr // 15
	EnableMemPattern                         uintptr // 16
	DisableMemPattern                        uintptr // 17
	EnableCpuMemArena                        uintptr // 18
	DisableCpuMemArena                       uintptr // 19
	SetSessionLogId                          uintptr // 20
	SetSessionLogVerbosityLevel              uintptr // 21
	SetSessionLogSeverityLevel               uintptr // 22
	SetSessionGraphOptimizationLevel         uintptr // 23
	SetIntraOpNumThreads                     uintptr // 24
	SetInterOpNumThreads                     uintptr // 25
	CreateCustomOpDomain                     uintptr // 26
	CustomOpDomain_Add                       uintptr // 27
	AddCustomOpDomain                        uintptr // 28
	RegisterCustomOpsLibrary                 uintptr // 29
	SessionGetInputCount                     uintptr // 30
	SessionGetOutputCount                    uintptr // 31
	SessionGetOverridableInitializerCount    uintptr // 32
	SessionGetInputTypeInfo                  uintptr // 33
	SessionGetOutputTypeInfo                 uintptr // 34
	SessionGetOverridableInitializerTypeInfo uintptr // 35
	SessionGetInputName                      uintptr // 36
	SessionGetOutputName                     uintptr // 37
	SessionGetOverridableInitializerName     uintptr // 38
	CreateRunOptions                         uintptr // 39
	RunOptionsSetRunLogVerbosityLevel        uintptr // 40
	RunOptionsSetRunLogSeverityLevel         uintptr // 41
	RunOptionsSetRunTag                      uintptr // 42
	RunOptionsGetRunLogVerbosityLevel        uintptr // 43
	RunOptionsGetRunLogSeverityLevel         uintptr // 44
	RunOptionsGetRunTag                      uintptr // 45
	RunOptionsSetTerminate                   uintptr // 46
	RunOptionsUnsetTerminate                 uintptr // 47
	CreateTensorAsOrtValue                   uintptr // 48
	CreateTensorWithDataAsOrtValue           uintptr // 49
	IsTensor                                 uintptr // 50
	GetTensorMutableData                     uintptr // 51
	FillStringTensor                         uintptr // 52
	GetStringTensorDataLength                uintptr // 53
	GetStringTensorContent                   uintptr // 54
	CastTypeInfoToTensorInfo                 uintptr // 55
	GetOnnxTypeFromTypeInfo                  uintptr // 56
	CreateTensorTypeAndShapeInfo             uintptr // 57
	SetTensorElementType                     uintptr // 58
	SetDimensions                            uintptr // 59
	GetTensorElementType                     uintptr // 60
	GetDimensionsCount                       uintptr // 61
	GetDimensions                            uintptr // 62
	GetSymbolicDimensions                    uintptr // 63
	GetTensorShapeElementCount               uintptr // 64
	GetTensorTypeAndShape                    uintptr // 65
	GetTypeInfo                              uintptr // 66
	GetValueType                             uintptr // 67
	CreateMemoryInfo                         uintptr // 68
	CreateCpuMemoryInfo                      uintptr // 69
	CompareMemoryInfo                        uintptr // 70
	MemoryInfoGetName                        uintptr // 71
	MemoryInfoGetId                          uintptr // 72
	MemoryInfoGetMemType                     uintptr // 73
	MemoryInfoGetType                        uintptr // 74
	AllocatorAlloc                           uintptr // 75
	AllocatorFree                            uintptr // 76
	AllocatorGetInfo                         uintptr // 77
	GetAllocatorWithDefaultOptions           uintptr // 78
	AddFreeDimensionOverride                 uintptr // 79
	GetValue                                 uintptr // 80
	GetValueCount                            uintptr // 81
	CreateValue                              uintptr // 82
	CreateOpaqueValue                        uintptr // 83
	GetOpaqueValue                           uintptr // 84
	KernelInfoGetAttribute_float             uintptr // 85
	KernelInfoGetAttribute_int64             uintptr // 86
	KernelInfoGetAttribute_string            uintptr // 87
	KernelContext_GetInputCount              uintptr // 88
	KernelContext_GetOutputCount             uintptr // 89
	KernelContext_GetInput                   uintptr // 90
	KernelContext_GetOutput                  uintptr // 91
	ReleaseEnv                               uintptr // 92
	ReleaseStatus                            uintptr // 93
	ReleaseMemoryInfo                        uintptr // 94
	ReleaseSession                           uintptr // 95
	ReleaseValue                             uintptr // 96
	ReleaseRunOptions                        uintptr // 97
	ReleaseTypeInfo                          uintptr // 98
	ReleaseTensorTypeAndShapeInfo            uintptr // 99
	ReleaseSessionOptions                    uintptr // 100
	ReleaseCustomOpDomain                    uintptr // 101
	GetDenotationFromTypeInfo                uintptr // 102
	CastTypeInfoToMapTypeInfo                uintptr // 103
	CastTypeInfoToSequenceTypeInfo           uintptr // 104
	GetMapKeyType                            uintptr // 105
	GetMapValueType                          uintptr // 106
	GetSequenceElementType                   uintptr // 107
	ReleaseMapTypeInfo                       uintptr // 108
	ReleaseSequenceTypeInfo                  uintptr // 109
	SessionEndProfiling                      uintptr // 110
	SessionGetModelMetadata                  uintptr // 111
	ModelMetadataGetProducerName             uintptr // 112
	ModelMetadataGetGraphName                uintptr // 113
	ModelMetadataGetDomain                   uintptr // 114
	ModelMetadataGetDescription              uintptr // 115
	ModelMetadataLookupCustomMetadataMap     uintptr // 116
	ModelMetadataGetVersion                  uintptr // 117
	ReleaseModelMetadata                     uintptr // 118
	CreateEnvWithGlobalThreadPools           uintptr // 119
	DisablePerSessionThreads                 uintptr // 120
	CreateThreadingOptions                   uintptr // 121
	ReleaseThreadingOptions                  uintptr // 122
	ModelMetadataGetCustomMetadataMapKeys    uintptr // 123
	AddFreeDimensionOverrideByName           uintptr // 124
	GetAvailableProviders                    uintptr // 125
	ReleaseAvailableProviders                uintptr // 126
	GetStringTensorElementLength             uintptr // 127
	GetStringTensorElement                   uintptr // 128
	FillStringTensorElement                  uintptr // 129
	AddSessionConfigEntry                    uintptr // 130
	CreateAllocator                          uintptr // 131
	ReleaseAllocator                         uintptr // 132
}
