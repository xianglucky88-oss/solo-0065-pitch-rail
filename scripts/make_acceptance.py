#!/usr/bin/env python3
"""按任务书规格生成 8 kHz 单声道 PCM16 验收录音。

完整录音 full：
  32.7 Hz 稳定低音 [0, 222 ms)；
  停顿 30 ms        [222, 252 ms)；
  880 Hz 清楚短高音 [252, 276 ms)，仅 24 ms；
  其余为静音。

截短录音 truncated：
  只保留开头 50 ms 的 32.7 Hz 低音 [0, 50 ms)；
  高音 [252, 276 ms) 与其余时刻（静音）和完整录音一致。

用法：
  python3 -I scripts/make_acceptance.py [--duration-ms 1000] [--out acceptance]

同时写出可直接 `curl -X POST /api/run` 的 request-*.json（hopMs=40）。
"""

from __future__ import annotations

import argparse
import base64
import json
import math
import struct
import wave
from pathlib import Path

RATE = 8000
LOW_FREQ = 32.7
HIGH_FREQ = 880.0
LOW_END = 222          # ms
TRUNC_END = 50         # ms
GAP_END = 252          # ms （= LOW_END + 30）
HIGH_END = 276         # ms


def render(duration_ms: int, truncated: bool, amplitude: float = 0.55) -> bytes:
    n = RATE * duration_ms // 1000
    low_end = RATE * (TRUNC_END if truncated else LOW_END) // 1000
    high_start = RATE * GAP_END // 1000
    high_end = RATE * HIGH_END // 1000
    frames = bytearray()
    for i in range(n):
        value = 0.0
        if i < low_end:
            value = math.sin(2.0 * math.pi * LOW_FREQ * i / RATE)
        elif high_start <= i < high_end:
            value = math.sin(2.0 * math.pi * HIGH_FREQ * i / RATE)
        sample = int(round(amplitude * 32767 * value))
        sample = max(-32768, min(32767, sample))
        frames += struct.pack("<h", sample)
    return bytes(frames)


def write_wav(path: Path, pcm: bytes) -> None:
    with wave.open(str(path), "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(RATE)
        w.writeframes(pcm)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--duration-ms", type=int, default=1000)
    parser.add_argument("--out", type=Path, default=Path("acceptance"))
    args = parser.parse_args()

    args.out.mkdir(parents=True, exist_ok=True)
    names = {
        "full": args.out / "acceptance-full-32p7-to-222ms-880-252-276.wav",
        "truncated": args.out / "acceptance-truncated-50ms-low-880-252-276.wav",
    }
    for kind, path in names.items():
        truncated = kind == "truncated"
        pcm = render(args.duration_ms, truncated)
        write_wav(path, pcm)
        request = {
            "wav": base64.b64encode(path.read_bytes()).decode("ascii"),
            "a4": 440,
            "low": 32,
            "high": 1000,
            "threshold": 0.74,
            "hopMs": 40,
        }
        req_path = args.out / f"request-{kind}.json"
        req_path.write_text(json.dumps(request, ensure_ascii=False), encoding="utf-8")
        print(f"wrote {path} ({path.stat().st_size} bytes, {args.duration_ms} ms)")
        print(f"wrote {req_path}")


if __name__ == "__main__":
    main()
