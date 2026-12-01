// Minimal PCM16 WAV decoder for the evidence player. It extracts the raw
// sample arrays of every microphone channel without any resampling, mixing or
// effects, so single-channel audition is literally the corresponding mic's
// original samples.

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

// parseWavBytes returns { rate, channels, frames, samples: Float32Array[] }
// where samples[c] holds normalized [-1,1) raw PCM samples for channel c.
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
  if (format.tag !== 1 || format.bits !== 16) {
    throw new Error('证据试听只支持 PCM16 WAV');
  }
  const { channels, rate } = format;
  if (channels < 1 || channels > 2 || rate < 8000 || rate > 48000) {
    throw new Error('WAV 声道或采样率不受支持');
  }
  const frameBytes = channels * 2;
  const frames = Math.floor(data.size / frameBytes);
  const samples = Array.from({ length: channels }, () => new Float32Array(frames));
  for (let i = 0; i < frames; i++) {
    for (let c = 0; c < channels; c++) {
      const at = data.at + i * frameBytes + c * 2;
      const raw = readU16(bytes, at);
      const signed = raw >= 0x8000 ? raw - 0x10000 : raw;
      samples[c][i] = signed / 32768;
    }
  }
  return { rate, channels, frames, duration: frames / rate, samples };
}

export function parseWavBase64(base64) {
  return parseWavBytes(base64ToBytes(base64));
}

// modeForNote maps a result note's attribution to a player mode key.
export function modeForNote(note, channelCount) {
  if (channelCount <= 1 || !note || note.channel === 'mono') return 'stereo';
  if (note.channel === 'right') return 'right';
  if (note.channel === 'left') return 'left';
  return 'stereo';
}

export function channelLabel(mode) {
  if (mode === 'left') return '左话筒 L';
  if (mode === 'right') return '右话筒 R';
  return '原立体声';
}

export function clampSeconds(t, duration) {
  if (!Number.isFinite(t)) return 0;
  return Math.min(Math.max(t, 0), Math.max(0, duration));
}
