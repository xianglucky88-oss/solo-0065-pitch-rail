import { element } from './dom.js';
import { table } from './table.js';
import { fileLink } from './download.js';
import { player } from './player.js';
import { playRange } from './player-range.js';

const STATUS_META = {
  solo: { text: '可信单唱', cls: 'rv-solo' },
  dual: { text: '已确认双声', cls: 'rv-dual' },
  review: { text: '证据不足 · 待核', cls: 'rv-review' },
  silence: { text: '静音', cls: 'rv-silence' }
};

function fmtTime(t) {
  return t.toFixed(3);
}

function reviewCanvas(rv) {
  const canvas = element('canvas');
  canvas.width = 860;
  canvas.height = 270;
  canvas.setAttribute('aria-label', '单声部复核分段与单唱音高曲线');
  const ctx = canvas.getContext('2d');
  const W = canvas.width, H = canvas.height;
  const L = 46, R = 14, T = 18, B = 30;
  const pw = W - L - R, ph = H - T - B;
  const dur = rv.duration || rv.frames.at(-1)?.time || 1;
  const x = t => L + pw * t / dur;
  // 纵轴固定为验收搜索区间 180–700 Hz（对数）。
  const lo = Math.log2(180), hi = Math.log2(700);
  const y = hz => T + ph * (1 - (Math.log2(hz) - lo) / (hi - lo));

  ctx.fillStyle = '#10191d';
  ctx.fillRect(0, 0, W, H);

  // 分段背景带。
  for (const s of rv.segments) {
    const meta = STATUS_META[s.status] || STATUS_META.silence;
    const colors = { solo: 'rgba(111,211,163,.16)', dual: 'rgba(255,125,107,.20)', review: 'rgba(232,196,106,.18)' };
    ctx.fillStyle = colors[s.status] || 'rgba(160,170,170,.10)';
    ctx.fillRect(x(s.start), T, Math.max(2, x(s.end) - x(s.start)), ph);
    ctx.fillStyle = s.status === 'solo' ? '#6fd3a3' : s.status === 'dual' ? '#ff9d8a' : '#e8c46a';
    ctx.font = '11px system-ui';
    ctx.fillText(meta.text, x(s.start) + 4, T + 13);
  }

  // 频率参考线。
  ctx.strokeStyle = 'rgba(199,220,229,.18)';
  ctx.lineWidth = 1;
  ctx.font = '11px system-ui';
  const refs = [180, 220, 440, 523, 700];
  for (const f of refs) {
    const yy = y(f);
    ctx.beginPath();
    ctx.moveTo(L, yy);
    ctx.lineTo(W - R, yy);
    ctx.stroke();
    ctx.fillStyle = f === 440 ? '#9bd9ee' : '#8fa3a8';
    ctx.fillText(`${f}`, 8, yy + 4);
  }

  // 时间刻度。
  ctx.fillStyle = '#c7dce5';
  for (let t = 0; t <= dur + 1e-6; t += 0.5) {
    const xx = x(t);
    ctx.strokeStyle = 'rgba(199,220,229,.12)';
    ctx.beginPath();
    ctx.moveTo(xx, T + ph);
    ctx.lineTo(xx, T + ph + 4);
    ctx.stroke();
    ctx.fillText(`${t.toFixed(1)}s`, xx - 10, H - 10);
  }
  ctx.strokeStyle = '#4a6570';
  ctx.strokeRect(L, T, pw, ph);

  // 可信单唱帧的音高曲线（只有这些帧有音分/频率）。
  ctx.fillStyle = '#6fd3a3';
  for (const f of rv.frames) {
    if (f.status === 'solo' && f.hz != null) {
      ctx.fillRect(x(f.time) - 1.5, y(f.hz) - 1.5, 3, 3);
    }
  }
  return canvas;
}

function segmentTrack(rv, audio) {
  const wrap = element('div');
  wrap.className = 'rv-track-wrap';
  const track = element('div');
  track.className = 'rv-track';
  const dur = rv.duration || rv.frames.at(-1)?.time || 1;
  for (const s of rv.segments) {
    const meta = STATUS_META[s.status] || STATUS_META.silence;
    const left = 100 * s.start / dur;
    const width = Math.max(0.6, 100 * (s.end - s.start) / dur);
    const block = s.audition ? element('button') : element('div');
    block.className = `rv-block ${meta.cls}`;
    block.style.left = `${left}%`;
    block.style.width = `${width}%`;
    block.title = `${meta.text}｜${s.label}｜${fmtTime(s.start)}–${fmtTime(s.end)} s`;
    block.textContent = s.status === 'dual' ? `▶ ${s.label}` : s.label;
    if (s.audition) {
      block.type = 'button';
      block.setAttribute('aria-label', `点听已确认双声段 ${fmtTime(s.start)} 到 ${fmtTime(s.end)} 秒，到段末停止`);
      block.addEventListener('click', () => playRange(audio, s.start, s.end));
    } else if (s.status === 'solo') {
      block.addEventListener('click', () => playRange(audio, s.start, s.end));
      block.setAttribute('role', 'button');
      block.tabIndex = 0;
      block.addEventListener('keydown', e => {
        if (e.key === 'Enter' || e.key === ' ') playRange(audio, s.start, s.end);
      });
    }
    track.append(block);
  }
  wrap.append(track);
  const ruler = element('div');
  ruler.className = 'rv-ruler';
  for (let t = 0; t <= dur + 1e-6; t += 0.5) {
    const tick = element('span', `${t.toFixed(1)}s`);
    tick.style.left = `${100 * t / dur}%`;
    ruler.append(tick);
  }
  wrap.append(ruler);
  return wrap;
}

function summaryChips(rv) {
  const box = element('div');
  box.className = 'rv-chips';
  const chips = [
    { cls: 'rv-solo', title: '可信单唱', frames: rv.summary.SoloFrames, segs: rv.summary.SoloSegments, desc: '显示并下载单声音分，计入连续音符偏差' },
    { cls: 'rv-dual', title: '已确认双声', frames: rv.summary.DualFrames, segs: rv.summary.DualSegments, desc: '整段退出单唱评分，可在原录音点听到段末停' },
    { cls: 'rv-review', title: '证据不足待核', frames: rv.summary.ReviewFrames, segs: rv.summary.ReviewSegments, desc: '不评分，等待人工复核' }
  ];
  for (const c of chips) {
    const card = element('div');
    card.className = `rv-chip ${c.cls}`;
    card.append(element('strong', c.title));
    card.append(element('span', `${c.segs} 段 · ${c.frames} 帧`));
    card.append(element('small', c.desc));
    box.append(card);
  }
  return box;
}

function segmentTable(rv, audio) {
  const rows = rv.segments.map(s => {
    const meta = STATUS_META[s.status] || STATUS_META.silence;
    const score = s.status === 'solo' && s.bias != null
      ? `${s.bias.toFixed(2)} / ${s.spread?.toFixed(2) ?? '—'}`
      : '—';
    const voices = s.voices?.length ? s.voices.map(v => `${v.label} ${v.hz.toFixed(1)}Hz`).join('；') : '';
    return [
      meta.text,
      s.label + (voices ? `（${voices}）` : ''),
      `${fmtTime(s.start)}–${fmtTime(s.end)}`,
      `${(s.end - s.start).toFixed(3)}`,
      String(s.frames),
      score,
      ''
    ];
  });
  const wrap = table(['结论', '音符 / 声源', '区间 (s)', '时长 (s)', '帧数', '平均音分/标准差', '试听'], rows);
  const tbody = wrap.querySelector('tbody');
  Array.from(tbody.rows).forEach((tr, i) => {
    const s = rv.segments[i];
    tr.cells[0].classList.add('rv-badge-cell', STATUS_META[s.status]?.cls || '');
    tr.cells[0].title = s.reason || '';
    const action = tr.cells[tr.cells.length - 1];
    const btn = element('button', s.status === 'dual' ? '点听双声段' : '点听本段');
    btn.type = 'button';
    btn.className = 'rv-listen';
    btn.addEventListener('click', () => playRange(audio, s.start, s.end));
    action.append(btn);
  });
  return wrap;
}

function frameTable(rv) {
  const rows = rv.frames.map(f => {
    const meta = STATUS_META[f.status] || STATUS_META.silence;
    const cands = (f.candidates || []).slice(0, 3)
      .map(c => `${c.hz.toFixed(0)}${c.role === 'primary' ? '*' : ''}`)
      .join(' / ');
    return [
      f.time.toFixed(3),
      meta.text,
      f.segmentId > 0 ? `#${f.segmentId}` : '—',
      cands || '—',
      f.status === 'solo' && f.cents != null ? f.cents.toFixed(2) : '—'
    ];
  });
  return table(['时间 (s)', '复核结论', '段', '候选基频 (Hz, *主族)', '单声音分 (cent)'], rows);
}

export function presentReview(target, data, input, context = {}) {
  const rv = data.review;
  if (!rv) {
    target.replaceChildren(element('p', '该结果缺少复核报告，请重新运行处理。'));
    return;
  }
  const audio = player(input.wav);
  const box = element('div');
  box.className = 'review-view';

  const head = element('div');
  head.className = 'rv-head';
  head.append(element('h2', '单声部复核'));
  const mode = element('span', 'rv-mode-tag', '三态：可信单唱 / 已确认双声 / 证据不足待核');
  head.append(mode);
  box.append(head);

  if (context.title) {
    const cap = element('p');
    cap.className = 'rv-context';
    cap.textContent = `校样：${context.title}` + (context.expect ? `（验收要点：${context.expect}）` : '');
    box.append(cap);
  }

  box.append(summaryChips(rv));
  box.append(reviewCanvas(rv));
  box.append(segmentTrack(rv, audio));

  const audioWrap = element('div');
  audioWrap.className = 'rv-audio';
  audioWrap.append(audio);
  const hint = element('p', '点按色带或表格中的「点听」，将在同一份原始录音上播放该段区间，到段末自动停止；试听区间与标记区间完全一致。');
  hint.className = 'rv-hint';
  audioWrap.append(hint);
  box.append(audioWrap);

  box.append(element('h3', '复核分段'));
  box.append(segmentTable(rv, audio));

  const reasons = rv.segments.filter(s => s.reason && s.status !== 'solo');
  if (reasons.length) {
    const ul = element('ul');
    ul.className = 'rv-reasons';
    for (const s of reasons) {
      const li = element('li');
      li.textContent = `${STATUS_META[s.status].text} [${fmtTime(s.start)}–${fmtTime(s.end)} s]：${s.reason}`;
      ul.append(li);
    }
    box.append(ul);
  }

  const csv = fileLink('pitch-review-solo.csv', rv.csv, 'text/csv', '下载可信单唱逐帧音分 CSV（仅可信单唱帧）');
  csv.className = 'rv-csv-link';
  box.append(csv);

  const inspect = element('details');
  inspect.append(element('summary', `查看全部 ${rv.frames.length} 帧复核数据（非单唱帧不显示音分）`));
  inspect.append(frameTable(rv));
  box.append(inspect);

  target.replaceChildren(box);
}
