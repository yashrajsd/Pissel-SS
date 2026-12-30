"""Private stdin/stdout worker. No files are written and no network is used."""
import ctypes as c
import io
import json
from pathlib import Path
import re
import struct
import sys
import wave
import espeakng_loader
import numpy as np
import onnxruntime as ort

root = Path(sys.executable).parent.parent
opts = ort.SessionOptions()
opts.enable_mem_pattern = False
opts.execution_mode = ort.ExecutionMode.ORT_SEQUENTIAL
opts.graph_optimization_level = ort.GraphOptimizationLevel.ORT_ENABLE_BASIC
opts.intra_op_num_threads = 2
opts.add_session_config_entry("session.intra_op.allow_spinning", "0")
provider = "DmlExecutionProvider"
model = ort.InferenceSession(str(root / "model.int8.onnx"), opts, providers=[
    (provider, {"device_id": int(sys.argv[1])}), "CPUExecutionProvider"])
if model.get_providers()[0] != provider:
    raise RuntimeError("DirectML unavailable")
model.disable_fallback()
voices = np.fromfile(root / "voices.bin", np.float32).reshape(11, 511, 256)
tokens = dict(line.rsplit(" ", 1) for line in (root / "tokens.txt").read_text(encoding="utf8").splitlines())
lib = espeakng_loader.load_library()
if lib.espeak_Initialize(2, 0, espeakng_loader.get_data_path().encode(), 0) <= 0:
    raise RuntimeError("phoneme initialization failed")
phonemes = lib.espeak_TextToPhonemes
phonemes.restype = c.c_char_p
phonemes.argtypes = [c.POINTER(c.c_char_p), c.c_int, c.c_int]

def render(text, speaker):
    if lib.espeak_SetVoiceByName(b"en-gb" if speaker >= 7 else b"en-us"):
        raise RuntimeError("English voice not installed")
    segments = []
    for part in re.split(r"([,;:!?]|\.(?!\d))", text):
        if not part.strip():
            continue
        if part in ",;:!?.":
            segments.append(part)
            continue
        raw = c.c_char_p(part.encode())
        while raw.value:
            before = raw.value
            ipa = phonemes(c.byref(raw), 1, 2)
            if not ipa or before == raw.value:
                break
            segments.append(" " + ipa.decode())
    ipa = "".join(segments).strip().replace("ʧ","tʃ").replace("ʤ","dʒ").replace("ɝ","ɜːɹ")
    ids = [int(tokens[ch]) for ch in ipa if ch in tokens]
    if not 0 < len(ids) < 511:
        raise ValueError("invalid phoneme count")
    samples = model.run(None, {
        "tokens": np.array([[0, *ids, 0]], np.int64),
        "style": voices[speaker,len(ids):len(ids)+1],
        "speed": np.array([1],np.float32)
    })[0].reshape(-1)
    if not 0 < samples.size <= 24000*120 or not np.isfinite(samples).all() or np.max(np.abs(samples))<0.001:
        raise ValueError("invalid speech")
    data = io.BytesIO()
    with wave.open(data,"wb") as wav:
        wav.setparams((1,2,24000,0,"NONE",""))
        wav.writeframes((np.clip(samples,-1,1)*32767).astype("<i2").tobytes())
    return data.getvalue()

for line in sys.stdin.buffer:
    text, speaker = json.loads(line)
    audio = render(text, speaker)
    sys.stdout.buffer.write(struct.pack("<I",len(audio)) + audio)
    sys.stdout.buffer.flush()
