module cliprecorder

go 1.27.1

require (
	github.com/Allod-Solutions/go-ocr v0.0.0-20260824195935-2fc3ca77e24c
	github.com/egoist/mygo v0.5.5
	github.com/getcharzp/go-ocr v0.0.0-20261109083256-9cd886d7dbb0
	github.com/go-ole/go-ole v1.2.6
	github.com/moutend/go-wca v0.3.0
	github.com/mozillazg/go-pinyin v0.20.0
	golang.org/x/image v0.46.0
	golang.org/x/sys v0.48.0
)

require (
	github.com/ebitengine/purego v0.11.1 // indirect
	github.com/go-text/typesetting v0.3.5 // indirect
	github.com/up-zero/gotool v0.0.0-20260120011100-d685b2532b5a // indirect
	golang.org/x/text v0.43.0 // indirect
)

replace github.com/Allod-Solutions/go-ocr => ./third_party/paddleocr-go
