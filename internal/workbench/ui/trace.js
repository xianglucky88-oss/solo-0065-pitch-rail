import { element } from './dom.js';
export function trace(frames, duration) {
  const canvas = element('canvas');
  canvas.width = 840;
  canvas.height = 290;
  canvas.setAttribute('aria-label', '分帧音高曲线');
  const ctx = canvas.getContext('2d');
  const voiced = frames.filter(f => f.hz !== null);
  const low = Math.min(...voiced.map(f => Math.log2(f.hz))),
    high = Math.max(...voiced.map(f => Math.log2(f.hz)));
  const t = duration || frames.at(-1)?.time || 1;
  ctx.strokeStyle = '#4a6570';
  ctx.strokeRect(42, 20, 780, 225);
  ctx.fillStyle = '#c7dce5';
  ctx.font = '13px system-ui';
  ctx.fillText('0 s', 42, 268);
  ctx.fillText(`${t.toFixed(2)} s`, 780, 268);
  if (!voiced.length) {
    ctx.fillText('可信音高为空', 60, 42);
    return canvas;
  }
  ctx.fillText(`${(2 ** high).toFixed(0)} Hz`, 48, 39);
  ctx.fillText(`${(2 ** low).toFixed(0)} Hz`, 48, 237);
  ctx.fillStyle = '#9bd9ee';
  for (const f of voiced) {
    const x = 42 + 780 * f.time / t;
    const y = 225 - 185 * (Math.log2(f.hz) - low) / Math.max(.1, high - low);
    ctx.fillRect(x, y, 3, 3);
  }
  return canvas;
}
