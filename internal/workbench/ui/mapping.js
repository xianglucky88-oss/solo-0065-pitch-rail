// Frame-accurate source<->product mapping for the slow-practice draft.
//
// The source timeline is the original recording's sample frames at its own
// sample rate. The draft is assembled as:
//   [0, startFrame)                         verbatim prefix
//   [startFrame, startFrame+stretchFrames)  stretched selection
//   [startFrame+stretchFrames, outputFrames) verbatim suffix
// so the canonical time maps are piecewise linear with the exact frame
// counts returned by /api/stretch.

export function base64ToBytes(base64) {
  const binary = atob(base64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i += 1) {
    bytes[i] = binary.charCodeAt(i);
  }
  return bytes;
}

function ascii(bytes, at, length) {
  let text = '';
  for (let i = 0; i < length; i += 1) text += String.fromCharCode(bytes[at + i]);
  return text;
}

// Parses a PCM16 WAV carried as base64. Returns the original rate, channel
// count, source frame count and a mono Int16Array (averaged for stereo, which
// matches the backend's mono derivation).
export function parseWav(base64) {
  const bytes = base64ToBytes(base64);
  if (bytes.length < 44 || ascii(bytes, 0, 4) !== 'RIFF' || ascii(bytes, 8, 4) !== 'WAVE') {
    throw new Error('WAV 容器无效');
  }
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  let rate = 0;
  let channels = 0;
  let bits = 0;
  let dataOffset = -1;
  let dataSize = 0;
  for (let at = 12; at + 8 <= bytes.length; ) {
    const id = ascii(bytes, at, 4);
    const size = view.getUint32(at + 4, true);
    const body = at + 8;
    if (id === 'fmt ') {
      if (body + 16 <= bytes.length) {
        channels = view.getUint16(body + 2, true);
        rate = view.getUint32(body + 4, true);
        bits = view.getUint16(body + 14, true);
      }
    } else if (id === 'data' && dataOffset < 0) {
      dataOffset = body;
      dataSize = size;
      break;
    }
    at = body + size + (size % 2);
  }
  if (dataOffset < 0 || bits !== 16 || rate <= 0 || channels < 1 || channels > 2) {
    throw new Error('只支持 PCM16 WAV');
  }
  const stride = 2 * channels;
  const available = Math.min(dataSize || bytes.length - dataOffset, bytes.length - dataOffset);
  const frames = Math.floor(available / stride);
  const samples = new Int16Array(frames);
  for (let i = 0; i < frames; i += 1) {
    if (channels === 1) {
      samples[i] = view.getInt16(dataOffset + 2 * i, true);
    } else {
      const left = view.getInt16(dataOffset + 2 * (2 * i), true);
      const right = view.getInt16(dataOffset + 2 * (2 * i + 1), true);
      samples[i] = Math.round((left + right) / 2);
    }
  }
  return { rate, channels, bits, frames, samples };
}

const asSeconds = (frame, rate) => frame / rate;

// Source time (seconds on the original recording) -> draft time (seconds).
export function sourceToProductTime(time, map) {
  const { rate, startFrame: a, endFrame: b, selectedFrames: n, stretchFrames: k } = map;
  const startCut = asSeconds(a, rate);
  const endCut = asSeconds(b, rate);
  const stretchEnd = asSeconds(a + k, rate);
  if (time <= startCut) return time;
  if (time >= endCut) return stretchEnd + (time - endCut);
  return startCut + (time - startCut) * (k / n);
}

// Draft time (seconds) -> source time (seconds on the original recording).
export function productToSourceTime(time, map) {
  const { rate, startFrame: a, endFrame: b, selectedFrames: n, stretchFrames: k } = map;
  const startCut = asSeconds(a, rate);
  const endCut = asSeconds(b, rate);
  const stretchEnd = asSeconds(a + k, rate);
  if (time <= startCut) return time;
  if (time >= stretchEnd) return endCut + (time - stretchEnd);
  return startCut + (time - startCut) * (n / k);
}

// Frame-level canonical map for exact frame bookkeeping / tests.
export function sourceFrameToProductFrame(frame, map) {
  const { startFrame: a, endFrame: b, selectedFrames: n, stretchFrames: k } = map;
  if (frame <= a) return frame;
  if (frame >= b) return a + k + (frame - b);
  return a + Math.round(((frame - a) * k) / n);
}

export function clampFrame(frame, frames) {
  const value = Math.round(Number(frame));
  if (!Number.isFinite(value)) return 0;
  return Math.max(0, Math.min(frames, value));
}

export function formatSeconds(seconds, digits = 3) {
  return `${Number(seconds).toFixed(digits)} s`;
}
