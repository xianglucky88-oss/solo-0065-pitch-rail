import { get } from './http.js';

const post = (path, body) =>
  get(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
  });

export const liveApi = {
  start: (config, rate) => post('/api/live/start', { ...config, rate }),
  chunk: (id, first, pcmBase64) => post('/api/live/chunk', { id, first, pcm: pcmBase64 }),
  loss: (id, ranges) => post('/api/live/loss', { id, ranges }),
  snapshot: id => post('/api/live/snapshot', { id }),
  finish: id => post('/api/live/finish', { id })
};

// 小端 PCM16 编码为 base64。
export function pcm16ToBase64(samples) {
  const bytes = new Uint8Array(samples.length * 2);
  const view = new DataView(bytes.buffer);
  for (let i = 0; i < samples.length; i++) view.setInt16(i * 2, samples[i], true);
  let binary = '';
  const chunk = 0x8000;
  for (let i = 0; i < bytes.length; i += chunk) {
    binary += String.fromCharCode(...bytes.subarray(i, i + chunk));
  }
  return btoa(binary);
}
