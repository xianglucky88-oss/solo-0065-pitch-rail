import { element } from './dom.js';

const COLORS = {
  confirmed: '#9bd9ee',
  silent: '#8a979c',
  pending: '#c9a14a',
  gap: '#e0694f'
};
const STATUS_TEXT = {
  confirmed: '已确认',
  silent: '实际静音',
  pending: '待定',
  gap: '缺声'
};

// 实时四态画面：确认音高画实心点，静音/待定/缺声在底部状态轨分色标记。
export function renderLive(canvas, snapshot) {
  const ctx = canvas.getContext('2d');
  const W = canvas.width;
  const H = canvas.height;
  ctx.clearRect(0, 0, W, H);
  ctx.fillStyle = '#10191d';
  ctx.fillRect(0, 0, W, H);
  const left = 46;
  const right = 16;
  const top = 16;
  const plotH = 168;
  const trackY = top + plotH + 18;
  const frames = snapshot.frames;
  const totalSeconds = Math.max(1, snapshot.extent / snapshot.rate);
  const x = time => left + (W - left - right) * (time / totalSeconds);

  ctx.strokeStyle = '#4a6570';
  ctx.strokeRect(left, top, W - left - right, plotH);
  ctx.fillStyle = '#c7dce5';
  ctx.font = '12px system-ui';
  ctx.fillText('0 s', left, H - 8);
  ctx.fillText(`${totalSeconds.toFixed(2)} s`, W - right - 48, H - 8);
  ctx.fillStyle = COLORS.gap;
  for (const g of snapshot.gaps) {
    const x0 = x(g.begin);
    const x1 = x(g.final);
    ctx.fillRect(x0, top, Math.max(2, x1 - x0), plotH);
  }
  const voiced = frames.filter(f => f.hz !== null);
  if (!voiced.length) {
    ctx.fillStyle = '#c7dce5';
    ctx.fillText('等待可确认的音高…', left + 10, top + 22);
  } else {
    const lows = Math.min(...voiced.map(f => Math.log2(f.hz)));
    const highs = Math.max(...voiced.map(f => Math.log2(f.hz)));
    const y = hz => top + plotH - 10 - (plotH - 20) * (Math.log2(hz) - lows) / Math.max(0.1, highs - lows);
    ctx.fillStyle = '#c7dce5';
    ctx.fillText(`${(2 ** highs).toFixed(0)} Hz`, 4, top + 12);
    ctx.fillText(`${(2 ** lows).toFixed(0)} Hz`, 4, top + plotH - 4);
    for (const f of voiced) {
      ctx.fillStyle = COLORS.confirmed;
      ctx.fillRect(x(f.time) - 1.5, y(f.hz) - 1.5, 3, 3);
    }
  }
  // 底部状态轨：待定/静音/缺声逐帧标记。
  for (const f of frames) {
    if (f.status === 'confirmed') continue;
    ctx.fillStyle = COLORS[f.status] || '#888';
    ctx.fillRect(x(f.time) - 1, trackY, 3, 14);
  }
  ctx.fillStyle = '#8a979c';
  ctx.fillText('状态轨 →', left, trackY + 11);
}

export function renderLiveTable(body, snapshot) {
  body.replaceChildren();
  // 帧可能很多，只渲染最近 60 个与全部缺声/待定帧。
  const interesting = new Map();
  for (const f of snapshot.frames) {
    if (f.status === 'gap' || f.status === 'pending') interesting.set(f.index, f);
  }
  const tail = snapshot.frames.slice(-60);
  for (const f of tail) interesting.set(f.index, f);
  const rows = Array.from(interesting.values()).sort((a, b) => a.index - b.index);
  for (const f of rows) {
    const tr = body.insertRow();
    tr.classList.add(`st-${f.status}`);
    tr.insertCell().textContent = f.index;
    tr.insertCell().textContent = f.time.toFixed(3);
    const st = tr.insertCell();
    st.textContent = STATUS_TEXT[f.status] || f.status;
    st.className = `status-cell st-${f.status}`;
    tr.insertCell().textContent = f.hz === null ? '—' : `${f.hz.toFixed(1)} Hz`;
    tr.insertCell().textContent = `${f.devStart}–${f.devEnd}`;
  }
}

export function renderCounters(out, snapshot) {
  const counts = { confirmed: 0, silent: 0, pending: 0, gap: 0 };
  for (const f of snapshot.frames) counts[f.status] = (counts[f.status] || 0) + 1;
  out.textContent =
    `设备样点 ${snapshot.receivedEnd}/${snapshot.extent} · 帧 ${snapshot.frames.length} ` +
    `(确认 ${counts.confirmed} · 静音 ${counts.silent} · 待定 ${counts.pending} · 缺声 ${counts.gap}) ` +
    `· 最新音高滞后 ${snapshot.latestLatencyMs.toFixed(0)} ms`;
}

// 停录后的最终面板：实际声音播放器、最终音符（可点听）、边界修订、缺声区间。
export function renderFinal(panel, final) {
  panel.replaceChildren();
  panel.hidden = false;
  panel.append(element('h3', '最终连续音符（实际采到的声音）'));

  const audio = element('audio');
  audio.controls = true;
  audio.src = `data:audio/wav;base64,${final.wav}`;
  panel.append(audio);

  if (final.gaps.length) {
    const gapBox = element('p');
    gapBox.className = 'gap-summary';
    gapBox.textContent =
      `缺声区间 ${final.gaps.length} 段（与实际静音分开，播放器中为静音占位）：` +
      final.gaps.map(g => `${g.begin.toFixed(3)}–${g.final.toFixed(3)} s`).join('，');
    panel.append(gapBox);
  } else {
    panel.append(element('p', '本次采集无丢失源帧。'));
  }

  const noteHead = element('h4', '音符与边界修订（点击单元格点听最终区间）');
  panel.append(noteHead);
  const table = element('table');
  const head = table.createTHead().insertRow();
  for (const h of ['音符', '最终区间 (s)', '练习中预览区间', '边界修订', '帧听']) head.append(Object.assign(element('th'), { scope: 'col', textContent: h }));
  const tbody = table.createTBody();
  for (const rev of final.revisions) {
    const tr = tbody.insertRow();
    tr.insertCell().textContent = rev.label;
    tr.insertCell().textContent = `${rev.start.toFixed(3)}–${rev.end.toFixed(3)}`;
    tr.insertCell().textContent =
      rev.previewStart === null ? '（新增）' : `${rev.previewStart.toFixed(3)}–${rev.previewEnd.toFixed(3)}`;
    const changes = [];
    if (rev.newNote) changes.push('新增音符');
    if (rev.startChanged) changes.push('起点修订');
    if (rev.endChanged) changes.push('终点修订');
    tr.insertCell().textContent = changes.length ? changes.join('、') : '无修订';
    const play = element('button', '点听');
    play.addEventListener('click', () => {
      audio.currentTime = rev.start;
      audio.play().catch(() => {});
      setTimeout(() => audio.pause(), Math.max(80, (rev.end - rev.start) * 1000));
    });
    tr.insertCell().append(play);
  }
  panel.append(table);

  if (final.droppedPreviewNotes.length) {
    panel.append(element('p', `练习中预览但最终未成立的音符：${final.droppedPreviewNotes.map(n => n.label).join('、')}`));
  }

  const link = document.createElement('a');
  link.download = 'practice-final.csv';
  // final.csv 由 Go 的 []byte 经 JSON 编码，本身已是 base64 字符串。
  link.href = `data:text/csv;base64,${final.csv}`;
  link.textContent = '下载最终逐帧 CSV';
  panel.append(link);
}
