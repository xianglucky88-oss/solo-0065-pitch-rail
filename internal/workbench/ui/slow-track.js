// Frame-accurate selection track drawn on a canvas: waveform peaks, the
// existing pitch curve, detected note bands, and two draggable cut handles
// addressed in ORIGINAL recording sample frames (start inclusive, end exclusive).

const W = 960;
const H = 300;
const PAD = { left: 52, right: 14, top: 18, bottom: 30 };
const PLOT_W = W - PAD.left - PAD.right;
const PLOT_H = H - PAD.top - PAD.bottom;

function niceStep(duration, targetTicks = 9) {
  const raw = duration / targetTicks;
  const steps = [0.01, 0.02, 0.05, 0.1, 0.2, 0.5, 1, 2, 5, 10, 20];
  for (const step of steps) if (step >= raw) return step;
  return 30;
}

export class SelectionTrack {
  constructor(canvas, { info, frames = [], notes = [], cuts, onChange, onScrub }) {
    this.canvas = canvas;
    this.ctx = canvas.getContext('2d');
    this.info = info;
    this.frames = frames;
    this.notes = notes;
    this.cuts = { ...cuts };
    this.onChange = onChange;
    this.onScrub = onScrub;
    this.playhead = null;
    this.drag = null;
    this.scrubbing = false;

    const dpr = Math.min(window.devicePixelRatio || 1, 2);
    canvas.width = Math.round(W * dpr);
    canvas.height = Math.round(H * dpr);
    this.ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

    this.duration = info.frames / info.rate;
    this.peaksLo = new Int16Array(PLOT_W);
    this.peaksHi = new Int16Array(PLOT_W);
    this.buildPeaks();

    const voiced = frames.filter(f => f.hz !== null && f.hz > 0);
    this.logLow = voiced.length ? Math.min(...voiced.map(f => Math.log2(f.hz))) : Math.log2(220);
    this.logHigh = voiced.length ? Math.max(...voiced.map(f => Math.log2(f.hz))) : Math.log2(880);
    if (this.logHigh - this.logLow < 0.2) {
      const mid = (this.logHigh + this.logLow) / 2;
      this.logLow = mid - 0.1;
      this.logHigh = mid + 0.1;
    }

    this.onPointerDown = this.handlePointerDown.bind(this);
    this.onPointerMove = this.handlePointerMove.bind(this);
    this.onPointerUp = this.handlePointerUp.bind(this);
    this.onKeyDown = this.handleKeyDown.bind(this);
    canvas.addEventListener('pointerdown', this.onPointerDown);
    canvas.addEventListener('pointermove', this.onPointerMove);
    canvas.addEventListener('pointerup', this.onPointerUp);
    canvas.addEventListener('pointercancel', this.onPointerUp);
    canvas.addEventListener('keydown', this.onKeyDown);
    canvas.style.touchAction = 'none';
    canvas.setAttribute('role', 'application');
    canvas.setAttribute('aria-label', '原音高轨选段：拖动绿色起始切点与橙色结束切点，或使用旁边的采样帧输入框');
    this.render();
  }

  buildPeaks() {
    const samples = this.info.samples;
    const n = this.info.frames;
    for (let col = 0; col < PLOT_W; col += 1) {
      const f0 = Math.floor((col / PLOT_W) * n);
      const f1 = Math.max(f0 + 1, Math.floor(((col + 1) / PLOT_W) * n));
      let lo = 0;
      let hi = 0;
      for (let i = f0; i < f1 && i < n; i += 1) {
        const v = samples[i];
        if (v < lo) lo = v;
        if (v > hi) hi = v;
      }
      this.peaksLo[col] = lo;
      this.peaksHi[col] = hi;
    }
  }

  frameToX(frame) {
    return PAD.left + (frame / this.info.frames) * PLOT_W;
  }

  xToFrame(x) {
    const ratio = (x - PAD.left) / PLOT_W;
    return Math.max(0, Math.min(this.info.frames, Math.round(ratio * this.info.frames)));
  }

  setCuts(cuts) {
    this.cuts = { ...cuts };
    this.render();
  }

  setPlayhead(seconds) {
    this.playhead = Number.isFinite(seconds) ? seconds : null;
    this.render();
  }

  destroy() {
    this.canvas.removeEventListener('pointerdown', this.onPointerDown);
    this.canvas.removeEventListener('pointermove', this.onPointerMove);
    this.canvas.removeEventListener('pointerup', this.onPointerUp);
    this.canvas.removeEventListener('pointercancel', this.onPointerUp);
    this.canvas.removeEventListener('keydown', this.onKeyDown);
  }

  logicalPoint(event) {
    const rect = this.canvas.getBoundingClientRect();
    return {
      x: ((event.clientX - rect.left) / rect.width) * W,
      y: ((event.clientY - rect.top) / rect.height) * H
    };
  }

  handlePointerDown(event) {
    const point = this.logicalPoint(event);
    // The bottom time-axis strip scrubs the shared source position instead
    // of moving a cut handle.
    if (point.y >= H - PAD.bottom + 1) {
      this.scrubbing = true;
      this.canvas.setPointerCapture(event.pointerId);
      this.emitScrub(point.x);
      event.preventDefault();
      return;
    }
    const { x } = point;
    const f = this.xToFrame(x);
    const xa = this.frameToX(this.cuts.start);
    const xb = this.frameToX(this.cuts.end);
    let which;
    if (Math.abs(x - xa) <= 14 && Math.abs(x - xa) <= Math.abs(x - xb)) which = 'start';
    else if (Math.abs(x - xb) <= 14) which = 'end';
    else which = Math.abs(x - xa) <= Math.abs(x - xb) ? 'start' : 'end';
    this.drag = which;
    this.canvas.setPointerCapture(event.pointerId);
    this.applyDragFrame(f);
    event.preventDefault();
  }

  handlePointerMove(event) {
    if (this.scrubbing) {
      this.emitScrub(this.logicalPoint(event).x);
      return;
    }
    if (!this.drag) return;
    const { x } = this.logicalPoint(event);
    this.applyDragFrame(this.xToFrame(x));
  }

  emitScrub(x) {
    const seconds = (this.xToFrame(x) / this.info.frames) * this.duration;
    this.setPlayhead(seconds);
    this.onScrub?.(seconds);
  }

  handlePointerUp(event) {
    if (this.scrubbing) {
      this.scrubbing = false;
      try {
        this.canvas.releasePointerCapture(event.pointerId);
      } catch {
        /* capture may already be released */
      }
      return;
    }
    if (!this.drag) return;
    this.drag = null;
    try {
      this.canvas.releasePointerCapture(event.pointerId);
    } catch {
      /* capture may already be released */
    }
  }

  applyDragFrame(frame) {
    const next = { ...this.cuts };
    if (this.drag === 'start') {
      next.start = Math.max(0, Math.min(frame, next.end - 1));
    } else {
      next.end = Math.max(next.start + 1, Math.min(this.info.frames, frame));
    }
    this.cuts = next;
    this.render();
    this.onChange?.(next);
  }

  handleKeyDown(event) {
    const step = event.shiftKey ? 10 : 1;
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    event.preventDefault();
    const delta = event.key === 'ArrowRight' ? step : -step;
    const next = { ...this.cuts };
    next.start = Math.max(0, Math.min(next.end - 1, next.start + delta));
    this.cuts = next;
    this.render();
    this.onChange?.(next);
  }

  render() {
    const ctx = this.ctx;
    const { left: L, top: T, right: R, bottom: B } = PAD;
    const plotR = W - R;
    const plotB = H - B;
    ctx.clearRect(0, 0, W, H);
    ctx.fillStyle = '#10191d';
    ctx.fillRect(0, 0, W, H);

    // Plot frame and time grid.
    ctx.strokeStyle = '#43555a';
    ctx.lineWidth = 1;
    ctx.strokeRect(L + 0.5, T + 0.5, PLOT_W - 1, PLOT_H - 1);
    const step = niceStep(this.duration);
    ctx.fillStyle = '#9fb0b4';
    ctx.font = '11px system-ui, sans-serif';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'top';
    for (let t = 0; t <= this.duration + 1e-9; t += step) {
      const x = L + (t / this.duration) * PLOT_W;
      ctx.strokeStyle = 'rgba(67,85,90,0.55)';
      ctx.beginPath();
      ctx.moveTo(x, T);
      ctx.lineTo(x, plotB);
      ctx.stroke();
      ctx.fillText(`${t.toFixed(step < 0.1 ? 2 : step < 1 ? 1 : 0)}s`, x, plotB + 6);
    }

    // Detected note bands (original time markers).
    for (const note of this.notes) {
      const x0 = L + Math.max(0, note.start / this.duration) * PLOT_W;
      const x1 = L + Math.min(this.duration, note.end / this.duration) * PLOT_W;
      if (x1 - x0 < 1) continue;
      ctx.fillStyle = 'rgba(155,217,238,0.08)';
      ctx.fillRect(x0, T, x1 - x0, PLOT_H);
      ctx.fillStyle = '#cfe8f2';
      ctx.font = 'bold 11px system-ui, sans-serif';
      ctx.textAlign = 'left';
      ctx.textBaseline = 'top';
      if (x1 - x0 > 30) ctx.fillText(note.label, x0 + 4, T + 4);
    }

    // Selection highlight.
    const xa = this.frameToX(this.cuts.start);
    const xb = this.frameToX(this.cuts.end);
    ctx.fillStyle = 'rgba(155,217,238,0.15)';
    ctx.fillRect(xa, T, Math.max(1, xb - xa), PLOT_H);

    // Waveform peaks, dim outside the selection and bright inside.
    const midY = (T + plotB) / 2;
    const ampScale = PLOT_H / 2 - 6;
    for (let col = 0; col < PLOT_W; col += 1) {
      const x = L + col + 0.5;
      const frameMid = ((col + 0.5) / PLOT_W) * this.info.frames;
      const selected = frameMid >= this.cuts.start && frameMid < this.cuts.end;
      const lo = this.peaksLo[col] / 32768;
      const hi = this.peaksHi[col] / 32768;
      ctx.strokeStyle = selected ? '#9bd9ee' : '#567783';
      ctx.lineWidth = 1;
      ctx.beginPath();
      ctx.moveTo(x, midY - hi * ampScale);
      ctx.lineTo(x, midY - lo * ampScale);
      ctx.stroke();
    }

    // Pitch curve overlay.
    ctx.fillStyle = '#f2c14e';
    for (const f of this.frames) {
      if (f.hz === null || f.hz === undefined || f.hz <= 0) continue;
      const x = L + (f.time / this.duration) * PLOT_W;
      if (x < L || x > plotR) continue;
      const norm = (Math.log2(f.hz) - this.logLow) / (this.logHigh - this.logLow);
      const y = plotB - 6 - Math.max(0, Math.min(1, norm)) * (PLOT_H - 12);
      ctx.beginPath();
      ctx.arc(x, y, 2.1, 0, Math.PI * 2);
      ctx.fill();
    }

    // Playhead (source timeline).
    if (this.playhead !== null) {
      const px = L + Math.max(0, Math.min(1, this.playhead / this.duration)) * PLOT_W;
      ctx.strokeStyle = 'rgba(255,255,255,0.9)';
      ctx.lineWidth = 1.5;
      ctx.beginPath();
      ctx.moveTo(px, T - 2);
      ctx.lineTo(px, plotB);
      ctx.stroke();
    }

    this.drawHandle(xa, '起', '#86e3a8');
    this.drawHandle(xb, '止', '#ff9d76');
  }

  drawHandle(x, glyph, color) {
    const ctx = this.ctx;
    const { top: T, bottom: B } = PAD;
    const plotB = H - B;
    ctx.strokeStyle = color;
    ctx.lineWidth = 2.5;
    ctx.beginPath();
    ctx.moveTo(x, T);
    ctx.lineTo(x, plotB);
    ctx.stroke();
    // Grip cap above the plot.
    ctx.fillStyle = color;
    roundRect(ctx, x - 9, 2, 18, 16, 4);
    ctx.fill();
    ctx.fillStyle = '#102021';
    ctx.font = 'bold 11px system-ui, sans-serif';
    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    ctx.fillText(glyph, x, 10.5);
  }
}

function roundRect(ctx, x, y, w, h, r) {
  ctx.beginPath();
  ctx.moveTo(x + r, y);
  ctx.arcTo(x + w, y, x + w, y + h, r);
  ctx.arcTo(x + w, y + h, x, y + h, r);
  ctx.arcTo(x, y + h, x, y, r);
  ctx.arcTo(x, y, x + w, y, r);
  ctx.closePath();
}
