// 浏览器端最小 PCM16 WAV 解析 / base64 工具，供波形高台绘制与文件交接使用。

export function bytesToBase64(bytes) {
  let text = '';
  for (let i = 0; i < bytes.length; i += 8192) {
    text += String.fromCharCode(...bytes.subarray(i, i + 8192));
  }
  return btoa(text);
}

export async function fileToBase64(file) {
  const bytes = new Uint8Array(await file.arrayBuffer());
  return bytesToBase64(bytes);
}

export function readTextFile(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result || ''));
    reader.onerror = () => reject(reader.error || new Error('文件读取失败'));
    reader.readAsText(file);
  });
}

export function decodeWavBase64(base64) {
  if (!base64) return null;
  const binary = atob(base64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return parseWav(bytes);
}

function u16(dv, off) {
  return dv.getUint16(off, true);
}
function u32(dv, off) {
  return dv.getUint32(off, true);
}

export function parseWav(bytes) {
  if (bytes.length < 44) throw new Error('WAV 数据过短');
  const dv = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  if (String.fromCharCode(...bytes.subarray(0, 4)) !== 'RIFF' ||
      String.fromCharCode(...bytes.subarray(8, 12)) !== 'WAVE') {
    throw new Error('不是 RIFF/WAVE 文件');
  }
  let format = null;
  let data = null;
  for (let at = 12; at + 8 <= bytes.length;) {
    const id = String.fromCharCode(...bytes.subarray(at, at + 4));
    const size = u32(dv, at + 4);
    const body = at + 8;
    if (id === 'fmt ') format = bytes.subarray(body, body + Math.min(size, 16));
    if (id === 'data') data = bytes.subarray(body, body + size);
    at = body + size + (size % 2);
    if (size === 0) break;
  }
  if (!format || format.length < 16 || u16(new DataView(format.buffer, format.byteOffset), 0) !== 1) {
    throw new Error('只支持 PCM16 WAV');
  }
  const fdv = new DataView(format.buffer, format.byteOffset, format.byteLength);
  const channels = u16(fdv, 2);
  const rate = u32(fdv, 4);
  if (!data) throw new Error('WAV 缺少 data 块');
  const frameCount = Math.floor(data.length / (2 * channels));
  const mono = new Float32Array(frameCount);
  const dd = new DataView(data.buffer, data.byteOffset, data.byteLength);
  for (let i = 0; i < frameCount; i++) {
    let sum = 0;
    for (let c = 0; c < channels; c++) {
      sum += dd.getInt16(2 * (i * channels + c), true) / 32768;
    }
    mono[i] = sum / channels;
  }
  return { rate, channels, samples: mono, duration: frameCount / rate };
}

// 与后端 edgeGrid 对应的帧边界吸附网格。
export function edgeGrid(frames, hopSeconds) {
  const grid = [];
  if (!frames || !frames.length) return grid;
  grid.push(frames[0].time - hopSeconds / 2);
  for (const f of frames) grid.push(f.time + hopSeconds / 2);
  return grid;
}

export function snapTime(t, grid) {
  if (!grid || !grid.length) return t;
  let best = grid[0];
  let bestDist = Math.abs(t - best);
  for (const g of grid.slice(1)) {
    const d = Math.abs(t - g);
    if (d < bestDist) {
      best = g;
      bestDist = d;
    }
  }
  return best;
}

const SHARP_NAMES = ['C', 'C♯', 'D', 'D♯', 'E', 'F', 'F♯', 'G', 'G♯', 'A', 'A♯', 'B'];
export function noteName(midi) {
  return `${SHARP_NAMES[((midi % 12) + 12) % 12]}${Math.floor(midi / 12) - 1}`;
}
export function noteOptions(minMidi = 24, maxMidi = 96) {
  const out = [];
  for (let m = minMidi; m <= maxMidi; m++) out.push({ value: noteName(m), midi: m });
  return out;
}
