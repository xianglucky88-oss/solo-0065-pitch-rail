import { formatOriginalTime } from './play_plan.js';

// 在接收台画布上绘制原录音时间轴：所选窗范围、并集复听段、缺样帧、
// 断点与当前播放游标。所有位置都按原采样率换算成原录音时间。
export function drawListenTrack(canvas, model) {
  const ctx = canvas.getContext('2d');
  const W = canvas.width;
  const H = canvas.height;
  ctx.clearRect(0, 0, W, H);
  ctx.fillStyle = '#10191d';
  ctx.fillRect(0, 0, W, H);

  const { rate = 44100, frameCount = 0, review = null, cursor = null, breakpoint = null } = model;
  const duration = frameCount > 0 ? frameCount / rate : 0;
  const marginL = 52;
  const marginR = 18;
  const plotW = W - marginL - marginR;
  const xOf = position => marginL + (duration > 0 ? (position / frameCount) * plotW : 0);
  const xOfTime = seconds => marginL + (duration > 0 ? (seconds / duration) * plotW : 0);

  // 坐标轴。
  ctx.strokeStyle = '#43555a';
  ctx.lineWidth = 1;
  ctx.beginPath();
  ctx.moveTo(marginL, 118);
  ctx.lineTo(W - marginR, 118);
  ctx.stroke();
  ctx.fillStyle = '#9fb0b2';
  ctx.font = '12px system-ui';
  ctx.textBaseline = 'middle';
  ctx.fillText('0 s', marginL - 6, 132);
  if (duration > 0) ctx.fillText(`${duration.toFixed(2)} s（原录音）`, W - marginR - 78, 132);

  if (!review) {
    ctx.fillStyle = '#8fa0a2';
    ctx.fillText('载入主件后显示选窗时间轴', marginL, 60);
    return;
  }

  // 每个所选窗的中心与范围（细条）。
  review.windows.forEach((win, i) => {
    const y = 24 + i * 16;
    const x1 = xOf(win.start);
    const x2 = xOf(win.end);
    const ready = win.status === 'ready';
    ctx.fillStyle = ready ? 'rgba(155,217,238,0.35)' : 'rgba(255,185,167,0.28)';
    ctx.fillRect(x1, y, Math.max(2, x2 - x1), 10);
    ctx.strokeStyle = ready ? '#9bd9ee' : '#ffb9a7';
    ctx.strokeRect(x1, y, Math.max(2, x2 - x1), 10);
    const cx = xOf(win.frameIndex * 0 + win.center * rate);
    ctx.fillStyle = ready ? '#e8f6fb' : '#ffd2c6';
    ctx.beginPath();
    ctx.arc(cx, y + 5, 3, 0, Math.PI * 2);
    ctx.fill();
    ctx.fillStyle = '#c6d0cc';
    ctx.fillText(`窗${i + 1} ${win.center.toFixed(3)}s`, Math.min(cx + 5, W - 110), y + 5);
  });

  // 合并后的连续复听段（粗条）。
  const barY = 86;
  for (const seg of review.plan.segments ?? []) {
    const x1 = xOf(seg.start);
    const x2 = xOf(seg.end);
    ctx.fillStyle = 'rgba(120,200,170,0.55)';
    ctx.fillRect(x1, barY, Math.max(2, x2 - x1), 14);
  }
  ctx.fillStyle = '#9fc7b6';
  ctx.fillText('连续复听范围（重叠合并）', marginL, barY + 7);

  // 缺失帧红色刻度。
  for (const pos of review.plan.missing ?? []) {
    const x = xOf(pos);
    ctx.strokeStyle = '#ff7a5c';
    ctx.lineWidth = 2;
    ctx.beginPath();
    ctx.moveTo(x, 18);
    ctx.lineTo(x, 116);
    ctx.stroke();
  }

  // 断点虚线。
  const bp = breakpoint ?? review.plan.breakpoint;
  if (bp != null) {
    const x = xOf(bp);
    ctx.strokeStyle = '#ff5c3d';
    ctx.lineWidth = 1.5;
    ctx.setLineDash([5, 4]);
    ctx.beginPath();
    ctx.moveTo(x, 14);
    ctx.lineTo(x, 118);
    ctx.stroke();
    ctx.setLineDash([]);
    ctx.fillStyle = '#ff9a83';
    ctx.fillText(`断点 帧${bp} · ${formatOriginalTime(bp, rate)}`, Math.min(x + 6, W - 190), 12);
  }

  // 播放游标。
  if (cursor != null) {
    const x = xOf(cursor);
    ctx.strokeStyle = '#f4f7ef';
    ctx.lineWidth = 2;
    ctx.beginPath();
    ctx.moveTo(x, 18);
    ctx.lineTo(x, 118);
    ctx.stroke();
    ctx.fillStyle = '#f4f7ef';
    ctx.fillText(formatOriginalTime(cursor, rate), Math.min(x + 5, W - 96), 108);
  }
  void xOfTime;
}

// 在音高曲线上叠加已选帧标记（发件台点选）。
export function drawSelectionMarks(canvas, frames, selectedFrameIndices) {
  const ctx = canvas.getContext('2d');
  const W = canvas.width;
  const H = canvas.height;
  const low = Math.min(...frames.filter(f => f.hz !== null).map(f => Math.log2(f.hz)), 0);
  const high = Math.max(...frames.filter(f => f.hz !== null).map(f => Math.log2(f.hz)), 1);
  const t = frames.at(-1)?.time || 1;
  const xOf = time => 42 + (780 * time) / t;
  const yOfHz = hz => 225 - 185 * ((Math.log2(hz) - low) / Math.max(0.1, high - low));
  for (const fi of selectedFrameIndices) {
    const f = frames[fi];
    if (!f) continue;
    const x = xOf(f.time);
    ctx.strokeStyle = '#ffd166';
    ctx.lineWidth = 1.5;
    ctx.setLineDash([4, 3]);
    ctx.beginPath();
    ctx.moveTo(x, 20);
    ctx.lineTo(x, 225);
    ctx.stroke();
    ctx.setLineDash([]);
    if (f.hz != null) {
      ctx.strokeStyle = '#ffd166';
      ctx.beginPath();
      ctx.arc(x, yOfHz(f.hz), 6, 0, Math.PI * 2);
      ctx.stroke();
    }
    ctx.fillStyle = '#ffd166';
    ctx.font = '12px system-ui';
    ctx.fillText(`选 #${fi}`, Math.min(x + 4, W - 60), 34);
  }
}

// 把画布上的指针事件坐标换算为曲线上的最近帧序号。
export function frameIndexFromPointer(canvas, event, frames) {
  const rect = canvas.getBoundingClientRect();
  const x = ((event.clientX - rect.left) / rect.width) * canvas.width;
  const t = frames.at(-1)?.time || 1;
  const time = ((x - 42) / 780) * t;
  let best = -1;
  let bestDistance = Infinity;
  frames.forEach((f, i) => {
    const d = Math.abs(f.time - time);
    if (d < bestDistance) {
      bestDistance = d;
      best = i;
    }
  });
  return best;
}
