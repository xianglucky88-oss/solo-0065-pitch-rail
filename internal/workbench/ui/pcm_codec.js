// PCM16/base64 解码与 WAV 元信息读取（浏览器与 Node 18+ 均可用 atob）。

export function decodeBase64Bytes(base64) {
  const binary = atob(base64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) bytes[i] = binary.charCodeAt(i);
  return bytes;
}

// 把交织的 PCM16LE 字节解码为按声道分开的 Float32（-1..1）。
export function decodeInterleavedPCM16(bytes, channels) {
  const frameCount = Math.floor(bytes.byteLength / 2 / channels);
  const dataView = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  const channelsData = Array.from({ length: channels }, () => new Float32Array(frameCount));
  for (let frame = 0; frame < frameCount; frame++) {
    for (let ch = 0; ch < channels; ch++) {
      channelsData[ch][frame] = dataView.getInt16((frame * channels + ch) * 2, true) / 32768;
    }
  }
  return { frameCount, channelsData };
}

// 从 base64 WAV 读取采样率/声道/位数/总帧长（扫描 RIFF 块，兼容带
// LIST 等附加块的文件）。
export function readWavMeta(base64) {
  const prefix = atob(String(base64).slice(0, 4096));
  const bytes = new Uint8Array(prefix.length);
  for (let i = 0; i < prefix.length; i++) bytes[i] = prefix.charCodeAt(i);
  if (bytes.length < 44 || String.fromCharCode(...bytes.subarray(0, 4)) !== 'RIFF' ||
    String.fromCharCode(...bytes.subarray(8, 12)) !== 'WAVE') {
    throw new Error('不是有效的 WAV 文件');
  }
  const view = new DataView(bytes.buffer);
  let offset = 12;
  let meta = null;
  let dataSize = 0;
  while (offset + 8 <= bytes.length) {
    const id = String.fromCharCode(...bytes.subarray(offset, offset + 4));
    const size = view.getUint32(offset + 4, true);
    const payload = offset + 8;
    if (id === 'fmt ' && payload + 16 <= bytes.length) {
      meta = {
        channels: view.getUint16(payload + 2, true),
        rate: view.getUint32(payload + 4, true),
        bits: view.getUint16(payload + 14, true),
      };
    } else if (id === 'data') {
      dataSize = size;
    }
    if (id === 'data' && meta) break; // data 头之后无需继续
    offset = payload + size + (size & 1);
    if (size > 1 << 24) break; // 异常块大小，避免死循环
  }
  if (!meta || meta.bits !== 16) throw new Error('只支持 PCM16 WAV');
  meta.frames = dataSize > 0 ? Math.floor(dataSize / (2 * meta.channels)) : 0;
  return meta;
}
