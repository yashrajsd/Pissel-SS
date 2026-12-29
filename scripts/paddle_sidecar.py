#!/usr/bin/env python3
"""
Isolated PaddleOCR (PP-OCRv5) local stdin/stdout JSON sidecar for Pixel -> Structure.

Runs with an app-managed virtual environment created from an existing Python installation,
or with compatible packages already present in the selected Python.

Protocol (newline-delimited JSON on stdin/stdout):
    -> {"op": "ping"}
    <- {"ok": true|false, "version": "...", "python_version": "...",
        "paddle_version": "...", "paddleocr_version": "...",
        "python_ok": true, "paddle_ok": true, "paddleocr_ok": true,
        "pil_ok": true, "numpy_ok": true, "missing_packages": [],
        "model_id": "...", "det_model_dir": "...", "rec_model_dir": "...",
        "device": "cpu|gpu", "loaded": false, "error": "..."}

    -> {"op": "load_model", "model_id": "ppocr-v5-mobile", "det_model_dir": "...",
        "rec_model_dir": "...", "device": "cpu|gpu", "language": "en"}
    <- {"ok": true, "model_id": "...", "device": "cpu|gpu", "version": "...",
        "init_duration_ms": 1234, "det_model_dir": "...", "rec_model_dir": "..."}

    -> {"op": "recognize", "image_b64": "...", "model_id": "...", "det_model_dir": "...",
        "rec_model_dir": "...", "language": "en", "device": "cpu|gpu"}
    <- {"ok": true, "model_id": "...", "device": "cpu|gpu", "version": "...",
        "init_duration_ms": 0, "duration_ms": 210,
        "lines": [{"text": "...", "confidence": 0.98,
                   "bbox": {"x":0,"y":0,"width":0,"height":0}, "words": []}]}

    -> {"op": "unload_model"}
    <- {"ok": true}

    -> {"op": "shutdown"}
    <- {"ok": true}
"""
import argparse
import base64
import gc
import io
import json
import os
import sys
import time
import traceback

# Keep the app-managed venv's site-packages available when launched by its Scripts executable.
_EXE_DIR = os.path.dirname(os.path.abspath(sys.executable))
if os.path.basename(_EXE_DIR).lower() == "scripts":
    _EXE_DIR = os.path.dirname(_EXE_DIR)
_SITE_PACKAGES = os.path.join(_EXE_DIR, "Lib", "site-packages")
if os.path.isdir(_SITE_PACKAGES) and _SITE_PACKAGES not in sys.path:
    sys.path.insert(0, _SITE_PACKAGES)

# Guard against known Paddle 3.x Windows CPU oneDNN crashes and skip slow source checks.
os.environ.setdefault("PADDLE_PDX_DISABLE_MODEL_SOURCE_CHECK", "True")
os.environ.setdefault("DISABLE_MODEL_SOURCE_CHECK", "True")
os.environ.setdefault("FLAGS_use_mkldnn", "0")
os.environ.setdefault("GLOG_minloglevel", "3")


def log_err(msg: str) -> None:
    sys.stderr.write(str(msg).rstrip() + "\n")
    sys.stderr.flush()


def reply(obj: dict) -> None:
    sys.stdout.write(json.dumps(obj, ensure_ascii=False) + "\n")
    sys.stdout.flush()


def probe_runtime() -> dict:
    info = {
        "python_executable": sys.executable,
        "python_version": sys.version.split()[0],
        "python_ok": True,
        "paddle_version": "",
        "paddle_ok": False,
        "paddleocr_version": "",
        "paddleocr_ok": False,
        "pil_ok": False,
        "numpy_ok": False,
        "missing_packages": [],
        "errors": [],
    }
    try:
        import paddle  # type: ignore

        info["paddle_version"] = getattr(paddle, "__version__", "")
        info["paddle_ok"] = True
    except Exception as exc:
        info["missing_packages"].append("paddlepaddle")
        info["errors"].append(f"PaddlePaddle package missing or failed to import: {exc}")

    try:
        import paddleocr  # type: ignore

        info["paddleocr_version"] = getattr(paddleocr, "__version__", "")
        info["paddleocr_ok"] = True
    except Exception as exc:
        info["missing_packages"].append("paddleocr")
        info["errors"].append(f"PaddleOCR package missing or failed to import: {exc}")

    try:
        import PIL  # type: ignore  # noqa: F401

        info["pil_ok"] = True
    except Exception as exc:
        info["missing_packages"].append("pillow")
        info["errors"].append(f"Pillow package missing: {exc}")

    try:
        import numpy  # type: ignore  # noqa: F401

        info["numpy_ok"] = True
    except Exception as exc:
        info["missing_packages"].append("numpy")
        info["errors"].append(f"NumPy package missing: {exc}")

    return info


def is_v3_api(paddleocr_mod) -> bool:
    ver = getattr(paddleocr_mod, "__version__", "") or ""
    parts = ver.split(".")
    if parts and parts[0].isdigit():
        return int(parts[0]) >= 3
    try:
        import inspect

        sig = inspect.signature(paddleocr_mod.PaddleOCR.__init__)
        return "text_detection_model_dir" in sig.parameters
    except Exception:
        return True


import subprocess
import tempfile
from pathlib import Path
from unittest.mock import patch


def _onnx_path(directory):
    root = Path(directory)
    source = root / "inference.json"
    weights = root / "inference.pdiparams"
    dest = root / "pixel-v1.onnx"
    if dest.is_file() and dest.stat().st_mtime_ns >= max(source.stat().st_mtime_ns, weights.stat().st_mtime_ns):
        return dest
    # Convert in a separate process: Paddle 3.0.0 on Windows cannot export PIR.
    converter = Path(sys.executable).parents[2] / "converter"
    with tempfile.TemporaryDirectory(dir=root) as tmp:
        output = Path(tmp) / "model.onnx"
        args = [sys.executable, "-c",
                "import sys,runpy;sys.path.insert(0,sys.argv.pop(1));runpy.run_module('paddle2onnx.command',run_name='__main__')",
                str(converter), "--model_dir", str(root), "--model_filename", source.name,
                "--params_filename", weights.name, "--save_file", str(output), "--opset_version", "17"]
        result = subprocess.run(args, stdout=subprocess.PIPE, stderr=subprocess.STDOUT,
                                timeout=150, creationflags=getattr(subprocess, "CREATE_NO_WINDOW", 0))
        if result.returncode or not output.is_file():
            raise RuntimeError("Conversion failed: " + result.stdout.decode(errors="replace")[-900:])
        output.replace(dest)
    return dest


class DirectMLInfer:
    """PaddleX single-input OCR predictor backed by DirectML."""
    def __init__(self, directory):
        import onnxruntime as ort
        options = ort.SessionOptions()
        options.log_severity_level = 3
        options.enable_mem_pattern = False
        options.execution_mode = ort.ExecutionMode.ORT_SEQUENTIAL
        options.intra_op_num_threads = 1
        device = int(os.environ.get("PIXEL_DML_ADAPTER", "0"))
        self.session = ort.InferenceSession(str(_onnx_path(directory)), options,
            providers=[("DmlExecutionProvider", {"device_id": device}), "CPUExecutionProvider"])
        if self.session.get_providers()[0] != "DmlExecutionProvider":
            raise RuntimeError("DirectML adapter unavailable")
        self.session.disable_fallback()
        self.name = self.session.get_inputs()[0].name

    def __call__(self, x):
        return self.session.run(None, {self.name: x[0]})


def _build_directml(kwargs):
    from paddleocr import PaddleOCR
    from paddlex.inference.models.base.predictor.base_predictor import BasePredictor
    # Keep PaddleX preprocessing, text decoding and box geometry unchanged.
    # This sidecar processes one request at a time. Scope the factory to construction.
    sessions = []
    def create(predictor):
        infer = DirectMLInfer(predictor.model_dir)
        sessions.append(infer)
        return infer
    with patch.object(BasePredictor, "create_static_infer", create):
        engine = PaddleOCR(**dict(kwargs, device="cpu"))
    if len(sessions) != 2:
        raise RuntimeError("Expected DirectML detection and recognition sessions")
    return engine, True, "gpu"


def _build_engine(model_id: str, det_dir: str, rec_dir: str, device: str, language: str):
    import paddleocr  # type: ignore
    from paddleocr import PaddleOCR  # type: ignore

    use_gpu = device == "gpu"
    target_device = "gpu:0" if use_gpu else "cpu"

    if is_v3_api(paddleocr):
        kwargs = {
            "use_doc_orientation_classify": False,
            "use_doc_unwarping": False,
            "use_textline_orientation": False,
            "device": target_device,
        }
        # PaddleX validates the configured model name against the local weights.
        if det_dir and rec_dir and model_id in ("ppocr-v5-mobile", "ppocr-v5-server"):
            mobile = model_id == "ppocr-v5-mobile"
            kwargs["text_detection_model_name"] = "PP-OCRv5_mobile_det" if mobile else "PP-OCRv5_server_det"
            kwargs["text_recognition_model_name"] = "en_PP-OCRv5_mobile_rec" if mobile else "PP-OCRv5_server_rec"
        if det_dir:
            kwargs["text_detection_model_dir"] = det_dir
        if rec_dir:
            kwargs["text_recognition_model_dir"] = rec_dir
        if not det_dir and not rec_dir and language:
            kwargs["lang"] = language
        if use_gpu and det_dir and rec_dir:
            return _build_directml(kwargs)
        return PaddleOCR(**kwargs), True, ("gpu" if use_gpu else "cpu")

    # PaddleOCR 2.x fallback
    kwargs = {
        "use_angle_cls": False,
        "use_gpu": use_gpu,
        "show_log": False,
    }
    if det_dir:
        kwargs["det_model_dir"] = det_dir
    if rec_dir:
        kwargs["rec_model_dir"] = rec_dir
    if language:
        kwargs["lang"] = language
    return PaddleOCR(**kwargs), False, ("gpu" if use_gpu else "cpu")


class EngineHolder:
    def __init__(self, default_model_id: str, default_det: str, default_rec: str, default_device: str):
        self.default_model_id = default_model_id
        self.default_det = default_det
        self.default_rec = default_rec
        self.default_device = default_device

        self.engine = None
        self.is_v3 = True
        self.active_key = None
        self.active_model_id = default_model_id
        self.active_det = default_det
        self.active_rec = default_rec
        self.active_device = default_device
        self.runtime = probe_runtime()

    def version_string(self) -> str:
        ocr_ver = self.runtime.get("paddleocr_version") or "unknown"
        tier = self.active_model_id or "PP-OCRv5"
        return f"PaddleOCR {ocr_ver} ({tier})"

    def unload(self) -> None:
        if self.engine is not None:
            self.engine = None
            self.active_key = None
            gc.collect()

    def ensure_runtime_ready(self) -> None:
        self.runtime = probe_runtime()
        if not self.runtime["paddle_ok"]:
            raise ImportError("PaddlePaddle package missing in isolated runtime (No module named 'paddle')")
        if not self.runtime["paddleocr_ok"]:
            raise ImportError("PaddleOCR package missing in isolated runtime (No module named 'paddleocr')")
        if not self.runtime["pil_ok"]:
            raise ImportError("Pillow package missing in isolated runtime (No module named 'PIL')")
        if not self.runtime["numpy_ok"]:
            raise ImportError("NumPy package missing in isolated runtime (No module named 'numpy')")

    def ensure_loaded(self, model_id: str, det_dir: str, rec_dir: str, device: str, language: str):
        model_id = model_id or self.default_model_id or "ppocr-v5-mobile"
        det_dir = det_dir if det_dir is not None else self.default_det
        rec_dir = rec_dir if rec_dir is not None else self.default_rec
        device = device or self.default_device or "cpu"
        language = language or "en"

        if det_dir and not os.path.isdir(det_dir):
            raise FileNotFoundError(f"Detection model missing: directory not found ({det_dir})")
        if rec_dir and not os.path.isdir(rec_dir):
            raise FileNotFoundError(f"Recognition model missing: directory not found ({rec_dir})")

        key = (model_id, det_dir, rec_dir, device, language)
        if self.engine is not None and self.active_key == key:
            return 0

        self.ensure_runtime_ready()
        # Release previous heavyweight model before loading the new one.
        if self.engine is not None:
            log_err(f"Unloading previous model {self.active_model_id!r} before loading {model_id!r}")
            self.unload()

        t0 = time.perf_counter()
        try:
            eng, is_v3, actual_dev = _build_engine(model_id, det_dir, rec_dir, device, language)
        except Exception as exc:
            if device == "gpu":
                log_err(f"GPU initialization failed ({exc}); falling back to CPU")
                eng, is_v3, actual_dev = _build_engine(model_id, det_dir, rec_dir, "cpu", language)
            else:
                raise

        init_ms = int((time.perf_counter() - t0) * 1000)
        self.engine = eng
        self.is_v3 = is_v3
        self.active_key = (model_id, det_dir, rec_dir, actual_dev, language)
        self.active_model_id = model_id
        self.active_det = det_dir
        self.active_rec = rec_dir
        self.active_device = actual_dev
        return init_ms


def parse_v3_result(results) -> list:
    lines = []
    for res in results or []:
        data = None
        # PaddleX builds a fresh serialized result on every .json access.
        payload = getattr(res, "json", None)
        if isinstance(payload, dict):
            data = payload.get("res", payload)
        elif isinstance(res, dict):
            data = res.get("res", res)
        elif isinstance(getattr(res, "res", None), dict):
            data = res.res
        if not data:
            continue
        polys = data.get("rec_polys") or data.get("dt_polys") or []
        texts = data.get("rec_texts") or []
        scores = data.get("rec_scores") or []
        for idx, text in enumerate(texts):
            if text is None:
                continue
            conf = float(scores[idx]) if idx < len(scores) else 0.0
            poly = polys[idx] if idx < len(polys) else []
            x0 = y0 = x1 = y1 = 0.0
            if len(poly) > 0:
                xs = [float(p[0]) for p in poly]
                ys = [float(p[1]) for p in poly]
                x0, y0, x1, y1 = min(xs), min(ys), max(xs), max(ys)
            lines.append({
                "text": str(text),
                "confidence": conf,
                "bbox": {
                    "x": x0,
                    "y": y0,
                    "width": max(1.0, x1 - x0) if len(poly) > 0 else 0.0,
                    "height": max(1.0, y1 - y0) if len(poly) > 0 else 0.0,
                },
                "words": [],
            })
    return lines


def parse_v2_result(result) -> list:
    lines = []
    for page in result or []:
        for item in page or []:
            pts, (text, conf) = item
            xs = [float(p[0]) for p in pts]
            ys = [float(p[1]) for p in pts]
            x0, y0, x1, y1 = min(xs), min(ys), max(xs), max(ys)
            lines.append({
                "text": str(text),
                "confidence": float(conf),
                "bbox": {
                    "x": x0,
                    "y": y0,
                    "width": max(1.0, x1 - x0),
                    "height": max(1.0, y1 - y0),
                },
                "words": [],
            })
    return lines


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--profile", default="balanced")
    parser.add_argument("--model-id", default="ppocr-v5-mobile")
    parser.add_argument("--det-model-dir", default="")
    parser.add_argument("--rec-model-dir", default="")
    parser.add_argument("--device", default="cpu")
    parser.add_argument("--models-dir", default="")
    args = parser.parse_args()

    holder = EngineHolder(
        default_model_id=args.model_id,
        default_det=args.det_model_dir,
        default_rec=args.rec_model_dir,
        default_device=args.device,
    )

    for raw in sys.stdin:
        raw = raw.strip()
        if not raw:
            continue
        try:
            req = json.loads(raw)
        except Exception as exc:
            reply({"ok": False, "error": f"invalid json: {exc}"})
            continue

        op = req.get("op", "")
        if op == "ping":
            rt = probe_runtime()
            holder.runtime = rt
            ok = rt["paddle_ok"] and rt["paddleocr_ok"] and rt["pil_ok"] and rt["numpy_ok"]
            resp = {
                "ok": ok,
                "version": holder.version_string(),
                "python_executable": rt["python_executable"],
                "python_version": rt["python_version"],
                "paddle_version": rt["paddle_version"],
                "paddleocr_version": rt["paddleocr_version"],
                "python_ok": rt["python_ok"],
                "paddle_ok": rt["paddle_ok"],
                "paddleocr_ok": rt["paddleocr_ok"],
                "pil_ok": rt["pil_ok"],
                "numpy_ok": rt["numpy_ok"],
                "missing_packages": rt["missing_packages"],
                "model_id": holder.active_model_id,
                "det_model_dir": holder.active_det,
                "rec_model_dir": holder.active_rec,
                "device": holder.active_device,
                "loaded": holder.engine is not None,
            }
            if not ok:
                resp["error"] = "; ".join(rt["errors"])
            reply(resp)
            continue

        if op == "unload_model":
            holder.unload()
            reply({"ok": True, "loaded": False})
            continue

        if op == "shutdown":
            holder.unload()
            reply({"ok": True})
            return

        if op == "load_model":
            try:
                init_ms = holder.ensure_loaded(
                    model_id=req.get("model_id", holder.default_model_id),
                    det_dir=req.get("det_model_dir", holder.default_det),
                    rec_dir=req.get("rec_model_dir", holder.default_rec),
                    device=req.get("device", holder.default_device),
                    language=req.get("language", "en"),
                )
                reply({
                    "ok": True,
                    "version": holder.version_string(),
                    "paddle_version": holder.runtime.get("paddle_version", ""),
                    "paddleocr_version": holder.runtime.get("paddleocr_version", ""),
                    "model_id": holder.active_model_id,
                    "det_model_dir": holder.active_det,
                    "rec_model_dir": holder.active_rec,
                    "device": holder.active_device,
                    "init_duration_ms": init_ms,
                })
            except Exception as exc:
                log_err(traceback.format_exc())
                reply({"ok": False, "error": str(exc)})
            continue

        if op != "recognize":
            reply({"ok": False, "error": f"unknown op: {op}"})
            continue

        try:
            import numpy as np  # type: ignore
            from PIL import Image  # type: ignore

            init_ms = holder.ensure_loaded(
                model_id=req.get("model_id", holder.default_model_id),
                det_dir=req.get("det_model_dir", holder.default_det),
                rec_dir=req.get("rec_model_dir", holder.default_rec),
                device=req.get("device", holder.default_device),
                language=req.get("language", "en"),
            )

            img_bytes = base64.b64decode(req["image_b64"])
            pil_img = Image.open(io.BytesIO(img_bytes)).convert("RGB")
            arr = np.array(pil_img)

            t0 = time.perf_counter()
            if holder.is_v3:
                try:
                    result = holder.engine.predict(arr)
                except Exception as exc:
                    if holder.active_device != "gpu":
                        raise
                    log_err(f"DirectML failed, retrying on CPU: {exc}")
                    holder.ensure_loaded(holder.active_model_id, holder.active_det, holder.active_rec,
                                         "cpu", req.get("language", "en"))
                    result = holder.engine.predict(arr)
                lines = parse_v3_result(result)
            else:
                result = holder.engine.ocr(arr, cls=False)
                lines = parse_v2_result(result)
            infer_ms = int((time.perf_counter() - t0) * 1000)

            reply({
                "ok": True,
                "version": holder.version_string(),
                "model_id": holder.active_model_id,
                "det_model_dir": holder.active_det,
                "rec_model_dir": holder.active_rec,
                "device": holder.active_device,
                "init_duration_ms": init_ms,
                "duration_ms": infer_ms,
                "lines": lines,
            })
        except Exception as exc:
            log_err(traceback.format_exc())
            reply({"ok": False, "error": str(exc)})


if __name__ == "__main__":
    main()
