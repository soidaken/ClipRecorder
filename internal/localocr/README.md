# Local OCR assets

Ctrl+B uses a locally maintained fork of Allod-Solutions/go-ocr with the Chinese/English PP-OCRv4 detection and recognition models. The pipeline follows PaddleOCR's detection preprocessing, DB-style box scoring and expansion, perspective crops, and recognition preprocessing; its pure-Go geometry is an adaptation rather than the official OpenCV implementation. All inference runs locally. The embedded files are extracted on first use to the user's ClipRecorder OCR cache; no model download is needed at runtime. The fork retains its license and attribution in third_party/paddleocr-go.

Sources and SHA-256:

- `det.onnx`: [RapidOCR PP-OCRv4 detection](https://huggingface.co/SWHL/RapidOCR/resolve/main/PP-OCRv4/ch_PP-OCRv4_det_infer.onnx), `d2a7720d45a54257208b1e13e36a8479894cb74155a5efe29462512d42f49da9`.
- `rec.onnx`: [RapidOCR PP-OCRv4 recognition](https://huggingface.co/SWHL/RapidOCR/resolve/main/PP-OCRv4/ch_PP-OCRv4_rec_infer.onnx), `48fc40f24f6d2a207a2b1091d3437eb3cc3eb6b676dc3ef9c37384005483683b`.
- `dict.txt`: [PaddleOCR character dictionary](https://github.com/PaddlePaddle/PaddleOCR/blob/main/ppocr/utils/ppocr_keys_v1.txt), with a space appended as the final character to match the recognition model; `6c75309028bc1669bd3b352af871bfb3e5c9768678e36207cfc87dd4dc5b8479`.
- `onnxruntime.dll`: [go-ocr runtime distribution](https://huggingface.co/getcharzp/go-ocr), ONNX Runtime 1.28.3, signed by Microsoft; `4d2774a5f64e4a230b16b74b167171e92f65b0683c19680c1d04fb284b92a6e2`.

Projects: [go-ocr](https://github.com/getcharzp/go-ocr), [PaddleOCR](https://github.com/PaddlePaddle/PaddleOCR), [RapidOCR](https://github.com/RapidAI/RapidOCR), [ONNX Runtime](https://github.com/microsoft/onnxruntime).
