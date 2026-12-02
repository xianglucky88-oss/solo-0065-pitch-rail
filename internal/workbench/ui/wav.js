// 解码浏览器中 data URI 所用的 base64 PCM16 WAV，供复核画布绘制原录音波形。
// 仅支持本项目接受的 PCM16（单/双声道、8–48 kHz）；失败时返回 null。

export function decodeWavBase64(base64) {
  try {
    const binary = atob(base64);
    const bytes = new Uint8Array(binary.length);
    for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
    if (bytes.length < 44 || ascii(bytes, 0, 4) !== 'RIFF' || ascii(bytes, 8, 4) !== 'WAVE') {
      return null;
    }
    const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
    let format = null;
    let dataOffset = 0;
    let dataSize = 0;
    for (let at = 12; at + 8 <= bytes.length; ) {
      const id = ascii(bytes, at, 4);
      const size = view.getUint32(at + 4, true);
      const body = at + 8;
      if (id === 'fmt ') {
        format = {
          encoding: view.getUint16(body, true),
          channels: view.getUint16(body + 2, true),
          rate: view.getUint32(body + 4, true),
          bits: view.getUint16(body + 14, true)
        };
      } else if (id === 'data') {
        dataOffset = body;
        dataSize = size;
      }
      at = body + size + (size % 2);
      if (size === 0) break;
    }
    if (!format || format.encoding !== 1 || format.bits !== 16 || format.channels < 1) {
      return null;
    }
    const frameCount = Math.floor(Math.min(dataSize, bytes.length - dataOffset) / (2 * format.channels));
    const samples = new Float32Array(frameCount);
    for (let i = 0; i < frameCount; i++) {
      let sum = 0;
      for (let ch = 0; ch < format.channels; ch++) {
        const offset = dataOffset + (i * format.channels + ch) * 2;
        sum += view.getInt16(offset, true);
      }
      samples[i] = sum / (format.channels * 32768);
    }
    return { samples, rate: format.rate, channels: format.channels, duration: frameCount / format.rate };
  } catch {
    return null;
  }
}

function ascii(bytes, at, length) {
  let out = '';
  for (let i = 0; i < length; i++) out += String.fromCharCode(bytes[at + i]);
  return out;
}
