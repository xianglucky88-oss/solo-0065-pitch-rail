// Minimal PCM16 WAV decoding/encoding for the tuning-reference player. The
// decoded arrays are the recording's original samples: no resampling, mixing
// or effects are applied here. Playback and export both read from these
// arrays, so a given source span always yields the same reference span.

export function base64ToBytes(base64) {
  const text = String(base64).replace(/^data:[^,]*;base64,/, '').replace(/\s+/g, '');
  const binary = atob(text);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return bytes;
}

function readU16(bytes, at) {
  return bytes[at] | (bytes[at + 1] << 8);
}

function readU32(bytes, at) {
  return (bytes[at] | (bytes[at + 1] << 8) | (bytes[at + 2] << 16) | (bytes[at + 3] << 24)) >>> 0;
}

function fourCC(bytes, at) {
  return String.fromCharCode(bytes[at], bytes[at + 1], bytes[at + 2], bytes[at + 3]);
}

// parseWavBytes(bytes) -> { rate, channels, frames, duration,
// samples: Float32Array[] } with samples[c][i] in [-1, 1).
export function parseWavBytes(bytes) {
  if (bytes.length < 44 || fourCC(bytes, 0) !== 'RIFF' || fourCC(bytes, 8) !== 'WAVE') {
    throw new Error('不是有效的 WAV 容器');
  }
  let format = null;
  let data = null;
  for (let at = 12; at + 8 <= bytes.length;) {
    const id = fourCC(bytes, at);
    const size = readU32(bytes, at + 4);
    const body = at + 8;
    if (id === 'fmt ') {
      format = {
        tag: readU16(bytes, body),
        channels: readU16(bytes, body + 2),
        rate: readU32(bytes, body + 4),
        bits: readU16(bytes, body + 14)
      };
    } else if (id === 'data' && data === null) {
      data = { at: body, size: Math.min(size, bytes.length - body) };
    }
    at = body + size + (size % 2);
    if (size === 0) break;
  }
  if (!format || !data) throw new Error('WAV 缺少 fmt 或 data 块');
  if (format.tag !== 1 || format.bits !== 16) throw new Error('试听只支持 PCM16 WAV');
  const { channels, rate } = format;
  if (channels < 1 || channels > 2 || rate < 8000 || rate > 48000) {
    throw new Error('WAV 声道或采样率不受支持');
  }
  const frameBytes = channels * 2;
  const frames = Math.floor(data.size / frameBytes);
  const samples = Array.from({ length: channels }, () => new Float32Array(frames));
  for (let i = 0; i < frames; i++) {
    for (let c = 0; c < channels; c++) {
      const raw = readU16(bytes, data.at + i * frameBytes + c * 2);
      const signed = raw >= 0x8000 ? raw - 0x10000 : raw;
      samples[c][i] = signed / 32768;
    }
  }
  return { rate, channels, frames, duration: frames / rate, samples };
}

export function parseWavBase64(base64) {
  return parseWavBytes(base64ToBytes(base64));
}

// encodeWavPCM16 interleaves normalized channel arrays into a PCM16 WAV
// container at the recording's own rate, so an exported mix keeps the
// original duration and sample grid.
export function encodeWavPCM16(samples, rate) {
  const channels = samples.length;
  const frames = samples[0].length;
  const dataLen = frames * channels * 2;
  const out = new Uint8Array(44 + dataLen);
  const view = new DataView(out.buffer);
  const writeCC = (at, text) => {
    for (let i = 0; i < text.length; i++) out[at + i] = text.charCodeAt(i);
  };
  writeCC(0, 'RIFF');
  view.setUint32(4, 36 + dataLen, true);
  writeCC(8, 'WAVE');
  writeCC(12, 'fmt ');
  view.setUint32(16, 16, true);
  view.setUint16(20, 1, true);
  view.setUint16(22, channels, true);
  view.setUint32(24, rate, true);
  view.setUint32(28, rate * channels * 2, true);
  view.setUint16(32, channels * 2, true);
  view.setUint16(34, 16, true);
  writeCC(36, 'data');
  view.setUint32(40, dataLen, true);
  let at = 44;
  for (let i = 0; i < frames; i++) {
    for (let c = 0; c < channels; c++) {
      let v = samples[c][i];
      // Clamp to the exact PCM16 range and scale by 32768, the same
      // convention used when decoding, so a decoded sample re-encodes
      // bit-for-bit (export == the samples that were auditioned).
      v = v > 32767 / 32768 ? 32767 / 32768 : v < -1 ? -1 : v;
      view.setInt16(at, Math.round(v * 32768), true);
      at += 2;
    }
  }
  return out;
}

export function clampSeconds(t, duration) {
  if (!Number.isFinite(t)) return 0;
  return Math.min(Math.max(t, 0), Math.max(0, duration));
}
