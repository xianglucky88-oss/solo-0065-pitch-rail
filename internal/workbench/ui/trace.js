import { element } from './dom.js';
const PLOT = {
  left: 42,
  top: 20,
  width: 780,
  height: 225
};
export function trace(frames, anchors, onSeek) {
  const canvas = element('canvas');
  canvas.width = 840;
  canvas.height = 290;
  canvas.setAttribute('aria-label', '分帧音高曲线（实际经过时间）');
  const ctx = canvas.getContext('2d');
  const voiced = frames.filter(f => f.hz !== null);
  const low = Math.min(...voiced.map(f => Math.log2(f.hz))),
    high = Math.max(...voiced.map(f => Math.log2(f.hz)));
  const t = frames.at(-1)?.time || 1;
  const xOf = time => PLOT.left + PLOT.width * time / t;
  ctx.strokeStyle = '#4a6570';
  ctx.strokeRect(PLOT.left, PLOT.top, PLOT.width, PLOT.height);
  ctx.fillStyle = '#c7dce5';
  ctx.font = '13px system-ui';
  ctx.fillText('0 s', PLOT.left, 268);
  ctx.fillText(`${t.toFixed(2)} s`, PLOT.left + PLOT.width - 40, 268);
  // 校正标记：在实测时间轴上标出三处独立计时器核对点。
  if (Array.isArray(anchors) && anchors.length) {
    ctx.strokeStyle = '#e0b062';
    ctx.fillStyle = '#e0b062';
    for (const a of anchors) {
      const x = xOf(a.time);
      if (x < PLOT.left || x > PLOT.left + PLOT.width) continue;
      ctx.beginPath();
      ctx.setLineDash([4, 4]);
      ctx.moveTo(x, PLOT.top);
      ctx.lineTo(x, PLOT.top + PLOT.height);
      ctx.stroke();
      ctx.setLineDash([]);
      ctx.fillText(`${a.time.toFixed(2)}s`, x - 14, PLOT.top - 4);
    }
    ctx.fillStyle = '#c7dce5';
  }
  if (!voiced.length) {
    ctx.fillText('可信音高为空', 60, 42);
    return canvas;
  }
  ctx.fillText(`${(2 ** high).toFixed(0)} Hz`, 48, 39);
  ctx.fillText(`${(2 ** low).toFixed(0)} Hz`, 48, 237);
  ctx.fillStyle = '#9bd9ee';
  for (const f of voiced) {
    const x = xOf(f.time);
    const y = PLOT.height - 185 * (Math.log2(f.hz) - low) / Math.max(.1, high - low);
    ctx.fillRect(x, y, 3, 3);
  }
  // 点击音高图：从点击位置对应的原 WAV 样点开始试听。
  canvas.style.cursor = onSeek ? 'pointer' : 'default';
  canvas.addEventListener('click', event => {
    if (!onSeek || !frames.length) return;
    const rect = canvas.getBoundingClientRect();
    const x = (event.clientX - rect.left) * canvas.width / rect.width;
    const time = (x - PLOT.left) / PLOT.width * t;
    let best = frames[0];
    let diff = Math.abs(best.time - time);
    for (const f of frames) {
      const d = Math.abs(f.time - time);
      if (d < diff) {
        best = f;
        diff = d;
      }
    }
    onSeek(best);
  });
  return canvas;
}
