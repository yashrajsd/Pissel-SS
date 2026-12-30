"""Maintainer-only: reproduce the bundled int8 Model2Vec table with NumPy."""
import hashlib
import json
from pathlib import Path
import struct
from urllib.request import urlopen

import numpy as np

ROOT = Path(__file__).resolve().parents[1]
REV = "bf8b056651a2c21b8d2565580b8569da283cab23"

def fetch(name, digest):
    path = ROOT / 'bin' / ('potion-' + name)
    path.parent.mkdir(exist_ok=True)
    if not path.exists():
        with urlopen(f'https://huggingface.co/minishlab/potion-base-8M/resolve/{REV}/{name}', timeout=90) as response:
            path.write_bytes(response.read())
    raw = path.read_bytes()
    if hashlib.sha256(raw).hexdigest() != digest:
        raise ValueError(f'Unexpected model asset: {name}')
    return raw

tokens = json.loads(fetch('tokenizer.json','e67e803f624fb4d67dea1c730d06e1067e1b14d830e2c2202569e3ef0f70bb50'))['model']['vocab']
raw = fetch('model.safetensors','f65d0f325faadc1e121c319e2faa41170d3fa07d8c89abd48ca5358d9a223de2')
start = 8 + struct.unpack_from('<Q', raw)[0]
matrix = np.frombuffer(raw, dtype='<f4', offset=start).reshape(len(tokens), 256)
scales = np.abs(matrix).max(axis=1) / 127
quantized = np.rint(matrix / np.where(scales == 0, 1, scales)[:, None]).clip(-127,127).astype('i1')
with (ROOT / 'internal/memory/potion.i8').open('wb') as out:
    for token, index in sorted(tokens.items(), key=lambda item: item[1]):
        word = token.encode('utf-8')
        out.write(struct.pack('<H',len(word)) + word)
        out.write(struct.pack('<f',scales[index]))
        out.write(quantized[index].tobytes())

