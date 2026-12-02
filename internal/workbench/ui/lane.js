import { decodeWavBase64, snapTime } from './wave.js';

// 交互式音轨高台：上方原音波形，中间核准音符段（可点选 / 拖边界 / 双击拆分），
// 下方原始逐帧音高曲线；冲突范围用红色带标出。只读模式下点击段可试听。
const W = 980;
const H = 384;
const ML = 54;
const MR = 16;
const MT = 14;
const MB = 30;
const PLOT_W = W - ML - MR;
const WAVE_TOP = 20;
const WAVE_BOT = 92;
const BAR_TOP = 104;
const BAR_H = 34;
const PITCH_TOP = 152;
const PITCH_BOT = 330;
const AXIS_Y = 352;

export function mountLane(container, opts) {
  const canvas = document.createElement('canvas');
  canvas.width = W;
  canvas.height = H;
  canvas.className = 'pitch-lane';
  canvas.setAttribute('role', 'img');
  canvas.setAttribute('aria-label', '原音波形与核准音符区间高台');
  container.append(canvas);
  const ctx = canvas.getContext('2d');

  const state = {
    segments: opts.segments || [],
    selectedId: opts.selectedId || null,
    conflicts: opts.conflicts || [],
    frames: opts.frames || [],
    grid: opts.grid || [],
    duration: opts.duration || 1,
    editable: !!opts.editable,
    snap: opts.snap !== false,
    wav: opts.wav || null,
    hoverT: null
  };
  let audioData = null;
  if (state.wav) {
    try {
      audioData = decodeWavBase64(state.wav);
      if (audioData && audioData.duration > 0) state.duration = Math.max(state.duration, audioData.duration);
    } catch {
      audioData = null;
    }
  }

  const xToTime = x => ((x - ML) / PLOT_W) * state.duration;
  const timeToX = t => ML + (t / state.duration) * PLOT_W;
  const clampX = x => Math.max(ML, Math.min(W - MR, x));

  function timeTicks() {
    const target = state.duration / 9;
    const steps = [0.05, 0.1, 0.25, 0.5, 1, 2, 5, 10];
    let step = steps[steps.length - 1];
    for (const s of steps) if (s >= target) { step = s; break; }
    const ticks = [];
    for (let t = 0; t <= state.duration + 1e-9; t += step) ticks.push(t);
    return ticks;
  }

  function pitchRange() {
    const voiced = state.frames.filter(f => f.hz != null);
    if (!voiced.length) return null;
    let lo = Math.min(...voiced.map(f => Math.log2(f.hz)));
    let hi = Math.max(...voiced.map(f => Math.log2(f.hz)));
    if (hi - lo < 0.25) {
      const mid = (lo + hi) / 2;
      lo = mid - 0.125;
      hi = mid + 0.125;
    }
    return { lo, hi };
  }

  function drawWaveform() {
    ctx.save();
    ctx.fillStyle = '#0e171a';
    ctx.fillRect(ML, WAVE_TOP, PLOT_W, WAVE_BOT - WAVE_TOP);
    ctx.strokeStyle = '#2c3e44';
    ctx.lineWidth = 1;
    ctx.strokeRect(ML + 0.5, WAVE_TOP + 0.5, PLOT_W - 1, WAVE_BOT - WAVE_TOP - 1);
    ctx.beginPath();
    ctx.moveTo(ML, (WAVE_TOP + WAVE_BOT) / 2);
    ctx.lineTo(W - MR, (WAVE_TOP + WAVE_BOT) / 2);
    ctx.strokeStyle = '#24343a';
    ctx.stroke();
    if (audioData) {
      const samples = audioData.samples;
      const mid = (WAVE_TOP + WAVE_BOT) / 2;
      const amp = (WAVE_BOT - WAVE_TOP) / 2 - 3;
      ctx.strokeStyle = 'rgba(155,217,238,.75)';
      ctx.lineWidth = 1;
      ctx.beginPath();
      for (let px = 0; px < PLOT_W; px++) {
        const t0 = (px / PLOT_W) * state.duration;
        const t1 = ((px + 1) / PLOT_W) * state.duration;
        let i0 = Math.floor(t0 * audioData.rate);
        let i1 = Math.max(i0 + 1, Math.floor(t1 * audioData.rate));
        i0 = Math.max(0, Math.min(samples.length - 1, i0));
        i1 = Math.max(0, Math.min(samples.length, i1));
        let mn = 0;
        let mx = 0;
        for (let i = i0; i < i1; i++) {
          const v = samples[i];
          if (v < mn) mn = v;
          if (v > mx) mx = v;
        }
        const x = ML + px + 0.5;
        ctx.moveTo(x, mid - mx * amp);
        ctx.lineTo(x, mid - mn * amp);
      }
      ctx.stroke();
    } else {
      ctx.fillStyle = '#5d7077';
      ctx.font = '12px system-ui';
      ctx.fillText('波形不可用（载入源 WAV 后显示）', ML + 8, (WAVE_TOP + WAVE_BOT) / 2 + 4);
    }
    ctx.restore();
  }

  function drawAxis() {
    ctx.save();
    ctx.font = '12px system-ui';
    ctx.fillStyle = '#9fb2b8';
    ctx.textAlign = 'center';
    for (const t of timeTicks()) {
      const x = timeToX(t);
      ctx.strokeStyle = 'rgba(120,150,160,.18)';
      ctx.beginPath();
      ctx.moveTo(x, WAVE_TOP);
      ctx.lineTo(x, PITCH_BOT);
      ctx.stroke();
      ctx.fillText(`${t.toFixed(t < 1 ? 2 : 1)}s`, x, AXIS_Y + 4);
    }
    ctx.textAlign = 'left';
    ctx.fillStyle = '#7d9299';
    ctx.fillText('波形', 8, WAVE_TOP + 14);
    ctx.fillText('核准段', 8, BAR_TOP + 22);
    ctx.fillText('逐帧音高', 8, PITCH_TOP + 14);
    if (state.hoverT != null) {
      const hx = clampX(timeToX(state.hoverT));
      ctx.strokeStyle = 'rgba(240,243,237,.5)';
      ctx.setLineDash([3, 3]);
      ctx.beginPath();
      ctx.moveTo(hx, WAVE_TOP);
      ctx.lineTo(hx, PITCH_BOT);
      ctx.stroke();
      ctx.setLineDash([]);
      ctx.fillStyle = '#f0f3ed';
      ctx.textAlign = hx > W - MR - 70 ? 'right' : 'left';
      ctx.fillText(`${state.hoverT.toFixed(3)} s`, hx + (hx > W - MR - 70 ? -6 : 6), WAVE_TOP + 12);
    }
    ctx.restore();
  }

  function drawPitch() {
    ctx.save();
    ctx.fillStyle = '#0e171a';
    ctx.fillRect(ML, PITCH_TOP, PLOT_W, PITCH_BOT - PITCH_TOP);
    ctx.strokeStyle = '#2c3e44';
    ctx.strokeRect(ML + 0.5, PITCH_TOP + 0.5, PLOT_W - 1, PITCH_BOT - PITCH_TOP - 1);
    const pr = pitchRange();
    if (!pr) {
      ctx.fillStyle = '#5d7077';
      ctx.font = '12px system-ui';
      ctx.fillText('本区间没有可信音高帧', ML + 8, PITCH_TOP + 20);
      ctx.restore();
      return;
    }
    const yOf = hz => PITCH_BOT - ((Math.log2(hz) - pr.lo) / (pr.hi - pr.lo)) * (PITCH_BOT - PITCH_TOP - 8) - 4;
    ctx.font = '11px system-ui';
    ctx.fillStyle = '#8fa6ad';
    ctx.textAlign = 'left';
    ctx.fillText(`${(2 ** pr.hi).toFixed(0)} Hz`, ML + 6, PITCH_TOP + 14);
    ctx.fillText(`${(2 ** pr.lo).toFixed(0)} Hz`, ML + 6, PITCH_BOT - 4);
    ctx.fillStyle = '#9bd9ee';
    for (const f of state.frames) {
      if (f.hz == null) continue;
      const x = timeToX(f.time);
      const y = yOf(f.hz);
      ctx.fillRect(x - 1.5, y - 1.5, 3, 3);
    }
    ctx.restore();
  }

  function drawConflicts() {
    for (const c of state.conflicts) {
      const x0 = timeToX(c.start);
      const x1 = timeToX(c.end);
      ctx.save();
      ctx.fillStyle = 'rgba(255,122,92,.16)';
      ctx.fillRect(x0, MT, Math.max(2, x1 - x0), PITCH_BOT - MT);
      ctx.strokeStyle = '#ff8a66';
      ctx.lineWidth = 1.5;
      ctx.setLineDash([6, 4]);
      ctx.strokeRect(x0 + 0.5, MT + 0.5, Math.max(2, x1 - x0) - 1, PITCH_BOT - MT - 1);
      ctx.setLineDash([]);
      ctx.fillStyle = '#ffb9a7';
      ctx.font = 'bold 12px system-ui';
      ctx.textAlign = 'center';
      const label = `共同受影响 ${c.end - c.start >= 0.05 ? (c.end - c.start).toFixed(2) + 's' : ''}`;
      ctx.fillText(label, (x0 + x1) / 2, MT + 12);
      ctx.restore();
    }
  }

  function drawBars() {
    for (const s of state.segments) {
      const x0 = timeToX(s.start);
      const x1 = timeToX(s.end);
      const w = Math.max(4, x1 - x0);
      const selected = s.id === state.selectedId;
      const resolved = s.status === 'resolved' || s.kind === 'resolved';
      ctx.save();
      const grad = ctx.createLinearGradient(0, BAR_TOP, 0, BAR_TOP + BAR_H);
      if (resolved) {
        grad.addColorStop(0, 'rgba(126,224,168,.55)');
        grad.addColorStop(1, 'rgba(74,168,124,.4)');
      } else if (selected) {
        grad.addColorStop(0, 'rgba(155,217,238,.6)');
        grad.addColorStop(1, 'rgba(91,168,196,.45)');
      } else {
        grad.addColorStop(0, 'rgba(155,217,238,.32)');
        grad.addColorStop(1, 'rgba(91,168,196,.22)');
      }
      ctx.fillStyle = grad;
      ctx.strokeStyle = selected ? '#e8fbff' : resolved ? '#86e0b0' : '#7fc6dd';
      ctx.lineWidth = selected ? 2 : 1.2;
      roundRect(ctx, x0, BAR_TOP, w, BAR_H, 6);
      ctx.fill();
      ctx.stroke();
      if (w > 30) {
        ctx.fillStyle = selected ? '#0e2024' : '#eaf6f8';
        ctx.font = 'bold 14px system-ui';
        ctx.textAlign = 'center';
        ctx.textBaseline = 'middle';
        const text = w > 64 ? `${s.label} ${s.start.toFixed(2)}–${s.end.toFixed(2)}` : s.label;
        ctx.fillText(text, (x0 + x1) / 2, BAR_TOP + BAR_H / 2 + 1);
      }
      ctx.textBaseline = 'alphabetic';
      if (state.editable) {
        ctx.fillStyle = selected ? '#e8fbff' : '#bfe6f2';
        for (const ex of [x0, x1]) {
          roundRect(ctx, ex - 3, BAR_TOP - 5, 6, BAR_H + 10, 3);
          ctx.fill();
        }
      }
      ctx.restore();
    }
  }

  function draw() {
    ctx.clearRect(0, 0, W, H);
    ctx.fillStyle = '#10191d';
    ctx.fillRect(0, 0, W, H);
    drawAxis();
    drawWaveform();
    drawPitch();
    drawConflicts();
    drawBars();
  }

  function roundRect(c, x, y, w, h, r) {
    const rr = Math.min(r, w / 2, h / 2);
    c.beginPath();
    c.moveTo(x + rr, y);
    c.arcTo(x + w, y, x + w, y + h, rr);
    c.arcTo(x + w, y + h, x, y + h, rr);
    c.arcTo(x, y + h, x, y, rr);
    c.arcTo(x, y, x + w, y, rr);
    c.closePath();
  }

  function eventPos(e) {
    const r = canvas.getBoundingClientRect();
    return {
      x: (e.clientX - r.left) * (W / r.width),
      y: (e.clientY - r.top) * (H / r.height)
    };
  }
  function edgeHit(x, y) {
    if (!state.editable || y < MT - 4 || y > PITCH_BOT + 4) return null;
    let best = null;
    let bestD = 9;
    for (const s of state.segments) {
      for (const [edge, t] of [['start', s.start], ['end', s.end]]) {
        const ex = timeToX(t);
        const d = Math.abs(x - ex);
        if (d <= bestD) {
          bestD = d;
          best = { id: s.id, edge };
        }
      }
    }
    return best;
  }
  function segmentAt(x, y) {
    if (y < BAR_TOP - 6 || y > BAR_TOP + BAR_H + 6) return null;
    const t = xToTime(clampX(x));
    for (const s of state.segments) {
      if (t >= s.start - 1e-6 && t <= s.end + 1e-6) return s;
    }
    return null;
  }

  let drag = null;
  canvas.addEventListener('pointerdown', e => {
    const p = eventPos(e);
    const hit = edgeHit(p.x, p.y);
    if (hit) {
      drag = { ...hit, pointerId: e.pointerId };
      canvas.setPointerCapture(e.pointerId);
      canvas.style.cursor = 'ew-resize';
      e.preventDefault();
      return;
    }
    const seg = segmentAt(p.x, p.y);
    if (seg) {
      if (opts.onSelect) opts.onSelect(seg.id);
      if (!state.editable && opts.onAudition) opts.onAudition(seg);
    }
  });
  canvas.addEventListener('pointermove', e => {
    const p = eventPos(e);
    const t = xToTime(clampX(p.x));
    state.hoverT = t;
    if (drag) {
      let nt = t;
      if (state.snap && state.grid.length) nt = snapTime(nt, state.grid);
      if (opts.onMoveEdge) opts.onMoveEdge(drag.id, drag.edge, nt);
    } else {
      const hit = edgeHit(p.x, p.y);
      canvas.style.cursor = hit ? 'ew-resize' : segmentAt(p.x, p.y) ? (state.editable ? 'pointer' : 'pointer') : 'crosshair';
      if (opts.onHoverTime) opts.onHoverTime(t);
    }
    draw();
  });
  const endDrag = e => {
    if (drag) {
      if (opts.onMoveEnd) opts.onMoveEnd(drag.id, drag.edge);
      drag = null;
      try { canvas.releasePointerCapture(e.pointerId); } catch { /* ignore */ }
    }
  };
  canvas.addEventListener('pointerup', endDrag);
  canvas.addEventListener('pointercancel', endDrag);
  canvas.addEventListener('pointerleave', () => {
    state.hoverT = null;
    draw();
  });
  canvas.addEventListener('dblclick', e => {
    if (!state.editable) return;
    const p = eventPos(e);
    const seg = segmentAt(p.x, p.y);
    if (!seg) return;
    let t = xToTime(clampX(p.x));
    if (state.snap && state.grid.length) t = snapTime(t, state.grid);
    if (opts.onSplitAt) opts.onSplitAt(seg.id, t);
  });

  draw();
  return {
    canvas,
    update(patch) {
      Object.assign(state, patch);
      draw();
    },
    redraw: draw,
    destroy() {
      canvas.remove();
    }
  };
}
