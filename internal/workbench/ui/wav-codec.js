// 解析 PCM16 WAV，返回单声道 Int16 样点与采样率。支持 1–2 声道。
export function parseWav(bytes) {
  const dv = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const readString = at => String.fromCharCode(...bytes.subarray(at, at + 4));
  if (bytes.length < 44 || readString(0) !== 'RIFF' || readString(8) !== 'WAVE') {
    throw new Error('不是有效的 WAV 文件');
  }
  let at = 12;
  let fmt = null;
  let data = null;
  while (at + 8 <= bytes.length) {
    const id = readString(at);
    const size = dv.getUint32(at + 4, true);
    const body = at + 8;
    if (id === 'fmt ') fmt = bytes.subarray(body, body + size);
    if (id === 'data') data = bytes.subarray(body, body + size);
    at = at + 8 + size + (size % 2);
  }
  if (!fmt || !data) throw new Error('WAV 缺少 fmt 或 data 块');
  const fv = new DataView(fmt.buffer, fmt.byteOffset, fmt.byteLength);
  const audioFormat = fv.getUint16(0, true);
  const channels = fv.getUint16(2, true);
  const rate = fv.getUint32(4, true);
  const bits = fv.getUint16(14, true);
  if (audioFormat !== 1 || bits !== 16) throw new Error('只支持 PCM16 WAV');
  if (channels < 1 || channels > 2) throw new Error('只支持 1–2 声道');
  if (rate < 8000 || rate > 48000) throw new Error('采样率须在 8–48 kHz');
  const samples = new Int16Array(data.length / (2 * channels));
  const ddv = new DataView(data.buffer, data.byteOffset, data.byteLength);
  for (let i = 0; i < samples.length; i++) {
    let sum = 0;
    for (let ch = 0; ch < channels; ch++) sum += ddv.getInt16((i * channels + ch) * 2, true);
    samples[i] = Math.trunc(sum / channels);
  }
  return { rate, samples };
}

// 单声道 Int16 样点打包为 PCM16 WAV。
export function buildWav(samples, rate) {
  const bytes = new Uint8Array(44 + samples.length * 2);
  const dv = new DataView(bytes.buffer);
  const write = (at, text) => {
    for (let i = 0; i < text.length; i++) dv.setUint8(at + i, text.charCodeAt(i));
  };
  write(0, 'RIFF');
  dv.setUint32(4, bytes.length - 8, true);
  write(8, 'WAVEfmt ');
  dv.setUint32(16, 16, true);
  dv.setUint16(20, 1, true);
  dv.setUint16(22, 1, true);
  dv.setUint32(24, rate, true);
  dv.setUint32(28, rate * 2, true);
  dv.setUint16(32, 2, true);
  dv.setUint16(34, 16, true);
  write(36, 'data');
  dv.setUint32(40, samples.length * 2, true);
  for (let i = 0; i < samples.length; i++) dv.setInt16(44 + i * 2, samples[i], true);
  return bytes;
}

export function wavToBase64(bytes) {
  let binary = '';
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
  }
  return btoa(binary);
}
