import { element } from './dom.js';
import { decodeWavBase64 } from './wav.js';
import { playRange, stopRange } from './segment.js';

const MARKER_COLORS = {
  start: '#5fd39a',
  peak: '#ff7a59',
  end: '#6ea8fe'
};

const ROLE_TEXT = {
  'bend-host': '推弦宿主（同一持续音）',
  'short-note': '独立短音（单独起奏）',
  reattack: '末尾重新起奏',
  note: '持续音'
};

export function reviewPanel(review, audio, wavBase64) {
  const box = element('div');
  box.className = 'review-panel';

  box.append(element('h3', '推弦复核模式'));
  const subtitle = element('p');
  subtitle.className = 'review-sub';
  subtitle.textContent =
    `独立细帧 ${review.hopMs?.toFixed?.(1) ?? 1} ms 一点、分析窗 ${review.windowMs?.toFixed?.(0) ?? 8} ms，` +
    `不随常规音高图的帧间隔变化：检出 ${review.summary?.bendCount ?? review.bends.length} 次连续推弦、` +
    `${review.summary?.eventCount ?? review.events.length} 个按静音分隔的发声段。`;
  box.append(subtitle);

  const legend = element('div');
  legend.className = 'marker-legend';
  for (const [key, text] of [['start', '推弦起点'], ['peak', '最高点'], ['end', '回到原音']]) {
    const item = element('span');
    item.className = 'legend-item';
    const dot = element('span');
    dot.className = 'legend-dot';
    dot.style.background = MARKER_COLORS[key];
    item.append(dot, document.createTextNode(text));
    legend.append(item);
  }
  box.append(legend);

  const canvasWrap = element('div');
  canvasWrap.className = 'review-canvas-wrap';
  const canvas = element('canvas');
  canvas.width = 980;
  canvas.height = 430;
  canvas.setAttribute('role', 'img');
  canvas.setAttribute('aria-label', '原录音波形与推弦起点、最高点、回到原音位置标注图');
  canvasWrap.append(canvas);
  box.append(canvasWrap);
  drawReviewCanvas(canvas, review, wavBase64);

  for (const bend of review.bends || []) {
    box.append(bendCard(bend, audio));
  }
  box.append(eventTable(review, audio));

  const note = element('p');
  note.className = 'review-note';
  note.textContent =
    '读法：推弦前后是同一个持续音，弯音部分不计入该音的稳定音准统计，最高偏移按推弦前的稳定音计算；' +
    '与推弦最高点同音高的短音（如校样中的 A4）因前后有静音分隔，仍作为独立音符列出并可单独复听。' +
    '点击推弦按钮只播放该次上推与回落区间，点击短音按钮只播放它自己的原声区间，均按标注的区间两端停止。';
  box.append(note);

  return box;
}

function bendCard(bend, audio) {
  const card = element('div');
  card.className = 'bend-card';

  const head = element('div');
  head.className = 'bend-card-head';
  const ordinal = (bend.id || 'bend-1').split('-')[1] || '1';
  head.append(element('h4', `第 ${ordinal} 次推弦 · ${bend.baseLabel} → ${bend.peakLabel}（${bend.direction === 'down' ? '下推' : '上推'}）`));
  const badge = element('span', `最高偏移 +${fmt(bend.maxOffsetCents, 1)} 音分`);
  badge.className = 'bend-badge';
  head.append(badge);
  card.append(head);

  const facts = [
    ['推弦起点', `${fmt(bend.start, 3)} s（${Math.round(bend.start * 1000)} ms）`],
    ['最高点', `${fmt(bend.peak, 3)} s（${Math.round(bend.peak * 1000)} ms）· ${fmt(bend.peakHz, 1)} Hz（${bend.peakLabel}）`],
    ['回到原音', `${fmt(bend.end, 3)} s（${Math.round(bend.end * 1000)} ms）`],
    ['上推 / 回落耗时', `${fmt(bend.upMs, 1)} ms / ${fmt(bend.downMs, 1)} ms`],
    ['最高偏移（相对推弦前稳定音）', `+${fmt(bend.maxOffsetCents, 1)} 音分；推弦前基音 ${fmt(bend.baseHz, 2)} Hz（${bend.baseLabel}）`],
    ['推弦前稳定音准', `${bend.stableBiasCents >= 0 ? '+' : ''}${fmt(bend.stableBiasCents, 2)} 音分，标准差 ${fmt(bend.stableSpreadCents, 2)}（${bend.stableFrames} 个稳定帧；弯音段不计入）`]
  ];
  const dl = element('dl');
  dl.className = 'bend-facts';
  for (const [term, value] of facts) {
    const row = element('div');
    row.className = 'bend-fact-row';
    row.append(element('dt', term), element('dd', value));
    dl.append(row);
  }
  card.append(dl);

  const button = element('button', `▶ 复听这次推弦（${fmt(bend.listenStart, 3)}–${fmt(bend.listenEnd, 3)} s）`);
  button.type = 'button';
  button.className = 'range-play primary';
  wireRangeButton(button, audio, bend.listenStart, bend.listenEnd);
  card.append(button);
  return card;
}

function eventTable(review, audio) {
  const wrap = element('div');
  wrap.className = 'review-table-wrap';
  wrap.append(element('h4', '复核发声段（原录音区间）'));
  const table = element('table');
  table.className = 'review-table';
  const thead = table.createTHead().insertRow();
  for (const label of ['发声段', '音高', '区间 (s)', '稳定音分', '复核角色', '复听']) {
    const th = element('th', label);
    th.scope = 'col';
    thead.append(th);
  }
  const tbody = table.createTBody();
  for (const ev of review.events || []) {
    const tr = tbody.insertRow();
    tr.insertCell().textContent = ev.label || '—';
    tr.insertCell().textContent = ev.hz ? `${ev.label} · ${fmt(ev.hz, 1)} Hz` : ev.label || '—';
    tr.insertCell().textContent = `${fmt(ev.start, 3)}–${fmt(ev.end, 3)}`;
    tr.insertCell().textContent = ev.stableFrames > 0 ? signed(ev.biasCents) : '—';
    tr.insertCell().textContent = ROLE_TEXT[ev.role] || ev.role;
    const playCell = tr.insertCell();
    const isBendHost = ev.role === 'bend-host';
    const button = element('button', isBendHost ? '试听整段（含推弦）' : `▶ 复听${ev.label || '该音'}`);
    button.type = 'button';
    button.className = 'range-play';
    wireRangeButton(button, audio, ev.playStart ?? ev.start, ev.playEnd ?? ev.end);
    playCell.append(button);
  }
  wrap.append(table);
  if (!(review.bends || []).length) {
    wrap.append(element('p', '本次录音未检出达到幅度门槛的连续推弦；上表仍按静音分隔列出全部发声段，可逐段复听。'));
  }
  return wrap;
}

function wireRangeButton(button, audio, start, end) {
  button.addEventListener('click', () => {
    if (button.dataset.playing === '1') {
      stopRange();
      return;
    }
    document.querySelectorAll('.range-play.playing').forEach(other => resetButton(other));
    markPlaying(button);
    playRange(audio, start, end, {
      onEnd: () => resetButton(button),
      onCancel: () => resetButton(button)
    });
  });
}

function markPlaying(button) {
  button.dataset.playing = '1';
  button.dataset.idleLabel = button.textContent;
  button.classList.add('playing');
  button.textContent = '■ 停止试听';
}

function resetButton(button) {
  if (!button.isConnected) return;
  button.dataset.playing = '';
  button.classList.remove('playing');
  if (button.dataset.idleLabel) button.textContent = button.dataset.idleLabel;
}

function drawReviewCanvas(canvas, review, wavBase64) {
  const ctx = canvas.getContext('2d');
  const W = canvas.width;
  const H = canvas.height;
  const M = { l: 58, r: 18, t: 28, b: 58 };
  const plotW = W - M.l - M.r;
  const axisBottom = H - M.b;
  const waveTop = M.t + 6;
  const waveBottom = M.t + 158;
  const pitchTop = waveBottom + 30;
  const pitchBottom = axisBottom - 26;

  const wav = wavBase64 ? decodeWavBase64(wavBase64) : null;
  const axisDur = Math.max(review.duration || 0, wav?.duration || 0) || 1;
  const xOf = t => M.l + plotW * (Math.max(0, Math.min(t, axisDur)) / axisDur);

  ctx.clearRect(0, 0, W, H);
  ctx.fillStyle = '#10191d';
  ctx.fillRect(0, 0, W, H);

  // 发声段底色
  const roleFill = {
    'bend-host': 'rgba(255,176,92,0.10)',
    'short-note': 'rgba(110,168,254,0.13)',
    reattack: 'rgba(95,211,154,0.11)',
    note: 'rgba(155,217,238,0.08)'
  };
  for (const ev of review.events || []) {
    ctx.fillStyle = roleFill[ev.role] || roleFill.note;
    ctx.fillRect(xOf(ev.start), M.t, Math.max(1, xOf(ev.end) - xOf(ev.start)), pitchBottom - M.t);
  }

  // 时间网格与轴
  const step = niceStep(axisDur, 9);
  ctx.strokeStyle = 'rgba(200,220,224,0.10)';
  ctx.fillStyle = '#9fb3b8';
  ctx.font = '12px system-ui, sans-serif';
  ctx.lineWidth = 1;
  const useMS = axisDur < 2;
  for (let t = 0; t <= axisDur + 1e-9; t += step) {
    const x = xOf(t);
    ctx.beginPath();
    ctx.moveTo(x, M.t);
    ctx.lineTo(x, axisBottom);
    ctx.stroke();
    const label = useMS ? `${Math.round(t * 1000)}` : t.toFixed(1);
    ctx.textAlign = 'center';
    ctx.fillText(label, x, axisBottom + 18);
  }
  ctx.textAlign = 'left';
  ctx.fillText(useMS ? '时间 (ms)' : '时间 (s)', M.l, axisBottom + 40);
  ctx.strokeStyle = 'rgba(200,220,224,0.35)';
  ctx.beginPath();
  ctx.moveTo(M.l, axisBottom);
  ctx.lineTo(W - M.r, axisBottom);
  ctx.stroke();

  // 原录音波形
  ctx.fillStyle = '#c6d0cc';
  ctx.font = '12px system-ui, sans-serif';
  ctx.fillText('原录音波形', M.l + 4, waveTop + 2);
  if (wav) {
    const samples = wav.samples;
    const cols = Math.floor(plotW);
    const centerY = (waveTop + waveBottom) / 2 + 6;
    const amp = (waveBottom - waveTop) / 2 - 8;
    ctx.strokeStyle = '#8fb8c4';
    ctx.lineWidth = 1;
    ctx.beginPath();
    for (let px = 0; px < cols; px++) {
      const t0 = axisDur * px / cols;
      const t1 = axisDur * (px + 1) / cols;
      const i0 = Math.floor(t0 * wav.rate);
      const i1 = Math.max(i0 + 1, Math.floor(t1 * wav.rate));
      let mn = 1;
      let mx = -1;
      for (let i = i0; i < i1 && i < samples.length; i++) {
        const v = samples[i];
        if (v < mn) mn = v;
        if (v > mx) mx = v;
      }
      const x = M.l + px + 0.5;
      ctx.moveTo(x, centerY + mn * amp);
      ctx.lineTo(x, centerY + mx * amp);
    }
    ctx.stroke();
  } else {
    ctx.strokeStyle = '#4a6570';
    ctx.beginPath();
    ctx.moveTo(M.l, (waveTop + waveBottom) / 2);
    ctx.lineTo(W - M.r, (waveTop + waveBottom) / 2);
    ctx.stroke();
  }

  // 细帧音高轮廓（相对 A4 的连续音分）
  const voiced = (review.frames || []).filter(f => f.voiced && f.cents !== null && f.cents !== undefined);
  ctx.fillStyle = '#c6d0cc';
  ctx.fillText('细帧音高（相对 A4，音分）', M.l + 4, pitchTop + 2);
  if (voiced.length >= 2) {
    let cMin = Infinity;
    let cMax = -Infinity;
    for (const f of voiced) {
      if (f.cents < cMin) cMin = f.cents;
      if (f.cents > cMax) cMax = f.cents;
    }
    const pad = Math.max(8, (cMax - cMin) * 0.08);
    cMin -= pad;
    cMax += pad;
    const yOf = c => pitchBottom - ((c - cMin) / (cMax - cMin)) * (pitchBottom - pitchTop);
    // 0 音分（A4）参考线；标签放左侧，避免与右侧量程刻度挤在一起
    if (0 >= cMin && 0 <= cMax) {
      const y0 = yOf(0);
      ctx.strokeStyle = 'rgba(240,243,237,0.18)';
      ctx.setLineDash([4, 4]);
      ctx.beginPath();
      ctx.moveTo(M.l, y0);
      ctx.lineTo(W - M.r, y0);
      ctx.stroke();
      ctx.setLineDash([]);
      ctx.font = '11px system-ui, sans-serif';
      ctx.textAlign = 'left';
      ctx.lineWidth = 3;
      ctx.strokeStyle = 'rgba(16,25,29,0.9)';
      ctx.strokeText('A4 0¢', M.l + 5, y0 - 4);
      ctx.fillStyle = '#c6d0cc';
      ctx.fillText('A4 0¢', M.l + 5, y0 - 4);
    }
    ctx.strokeStyle = '#9bd9ee';
    ctx.lineWidth = 2;
    ctx.beginPath();
    let pen = false;
    for (const f of (review.frames || [])) {
      if (!f.voiced || f.cents === null || f.cents === undefined) {
        pen = false;
        continue;
      }
      const x = xOf(f.time);
      const y = yOf(f.cents);
      if (!pen) {
        ctx.moveTo(x, y);
        pen = true;
      } else {
        ctx.lineTo(x, y);
      }
    }
    ctx.stroke();
    ctx.fillStyle = '#9fb3b8';
    ctx.textAlign = 'right';
    ctx.fillText(`${Math.round(cMax)}¢`, W - M.r - 4, pitchTop + 12);
    ctx.fillText(`${Math.round(cMin)}¢`, W - M.r - 4, pitchBottom - 2);
    ctx.textAlign = 'left';
  }

  // 推弦三个位置标注线
  for (const b of review.bends || []) {
    const markers = [
      { t: b.start, color: MARKER_COLORS.start, text: `${Math.round(b.start * 1000)}` },
      { t: b.peak, color: MARKER_COLORS.peak, text: `${Math.round(b.peak * 1000)}` },
      { t: b.end, color: MARKER_COLORS.end, text: `${Math.round(b.end * 1000)}` }
    ];
    for (const m of markers) {
      const x = xOf(m.t);
      ctx.strokeStyle = m.color;
      ctx.lineWidth = 2;
      ctx.setLineDash([6, 4]);
      ctx.beginPath();
      ctx.moveTo(x, M.t);
      ctx.lineTo(x, pitchBottom);
      ctx.stroke();
      ctx.setLineDash([]);
      // 顶部三角标记
      ctx.fillStyle = m.color;
      ctx.beginPath();
      ctx.moveTo(x, M.t - 2);
      ctx.lineTo(x - 5, M.t + 8);
      ctx.lineTo(x + 5, M.t + 8);
      ctx.closePath();
      ctx.fill();
      // 底部毫秒标签（带深色描边保证可读），独占最底一行避免与时间刻度重叠
      ctx.font = 'bold 12px system-ui, sans-serif';
      ctx.textAlign = 'center';
      ctx.lineWidth = 3;
      ctx.strokeStyle = 'rgba(16,25,29,0.9)';
      ctx.strokeText(m.text, x, axisBottom + 40);
      ctx.fillStyle = m.color;
      ctx.fillText(m.text, x, axisBottom + 40);
      ctx.textAlign = 'left';
    }
  }
}

function niceStep(duration, targetTicks) {
  const raw = duration / targetTicks;
  const candidates = [0.005, 0.01, 0.02, 0.05, 0.1, 0.2, 0.5, 1, 2, 5, 10];
  for (const c of candidates) {
    if (c >= raw) return c;
  }
  return 10;
}

function fmt(value, digits) {
  return typeof value === 'number' && Number.isFinite(value) ? value.toFixed(digits) : '—';
}

function signed(value) {
  if (typeof value !== 'number' || !Number.isFinite(value)) return '—';
  return `${value >= 0 ? '+' : ''}${value.toFixed(2)} 音分`;
}
