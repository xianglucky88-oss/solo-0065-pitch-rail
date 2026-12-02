import { element } from './dom.js';
import { stretch } from './http.js';
import { downloadBlob } from './download.js';
import {
  parseWav,
  base64ToBytes,
  sourceToProductTime,
  productToSourceTime,
  clampFrame
} from './mapping.js';
import { SelectionTrack } from './slow-track.js';

// Mounts the complete slow-practice workbench and returns its root element.
//   wav     : base64 PCM16 WAV of the source recording (same payload as /api/run)
//   notes   : pitch table from /api/run (source time markers)
//   frames  : per-frame pitch curve from /api/run
//   preset  : optional { startFrame, endFrame, ratio } suggestion
export function mountSlowCard({ wav, notes = [], frames = [], preset = null }) {
  const info = parseWav(wav);
  const sourceDuration = info.frames / info.rate;

  const presetCuts = preset && Number.isFinite(preset.startFrame) && Number.isFinite(preset.endFrame)
    ? {
        start: clampFrame(preset.startFrame, info.frames),
        end: clampFrame(preset.endFrame, info.frames)
      }
    : { start: 0, end: info.frames };
  if (presetCuts.end <= presetCuts.start) presetCuts.end = Math.min(info.frames, presetCuts.start + 1);

  const state = {
    cuts: presetCuts,
    ratio: preset && Number.isFinite(preset.ratio)
      ? Math.max(1.25, Math.min(2, preset.ratio))
      : 1.5,
    mode: 'original',
    sourceTime: 0,
    map: null,
    draft: null,
    generating: 0,
    lastKey: ''
  };

  const card = element('div');
  card.className = 'slow-card';
  card.id = 'slow-card';
  card.append(element('h3', '慢练稿 · 只把选区放慢（保留原音高）'));
  card.append(element('p', '在原音高轨上按原录音采样帧指定两个切点：起始帧含、结束帧不含；切点可以落在持续音中。仅选区被拉长，前后 PCM 逐样保留，成品为原采样率单声道 PCM16 WAV。'));

  // ---- Cut / ratio controls ----
  const controls = element('div');
  controls.className = 'slow-controls';

  const startInput = numberInput('slow-cut-start', '起始切点帧（含首帧）', 0, info.frames - 1, state.cuts.start);
  const startTimeOut = element('output');
  startTimeOut.id = 'slow-start-time';
  startTimeOut.className = 'frame-time';
  const endInput = numberInput('slow-cut-end', '结束切点帧（不含末帧）', 1, info.frames, state.cuts.end);
  const endTimeOut = element('output');
  endTimeOut.id = 'slow-end-time';
  endTimeOut.className = 'frame-time';
  const selectionOut = element('output');
  selectionOut.id = 'slow-selection-info';
  selectionOut.className = 'frame-time';

  const startField = element('label');
  startField.append(document.createTextNode('起始切点 · 采样帧（含）'), startInput, startTimeOut);
  const endField = element('label');
  endField.append(document.createTextNode('结束切点 · 采样帧（不含）'), endInput, endTimeOut);

  const ratioInput = document.createElement('input');
  ratioInput.type = 'range';
  ratioInput.id = 'slow-ratio';
  ratioInput.min = '1.25';
  ratioInput.max = '2';
  ratioInput.step = '0.01';
  ratioInput.value = String(state.ratio);
  ratioInput.setAttribute('aria-label', '放慢倍率，1.25 到 2 倍');
  const ratioOut = element('output', `${state.ratio.toFixed(2)}×`);
  ratioOut.id = 'slow-ratio-value';
  ratioOut.className = 'ratio-value';
  const ratioRow = element('span');
  ratioRow.className = 'ratio-row';
  ratioRow.append(ratioInput, ratioOut);
  const chips = element('span');
  chips.className = 'ratio-chips';
  for (const value of [1.25, 1.5, 1.75, 2]) {
    const chip = element('button', `${value.toFixed(2)}×`);
    chip.type = 'button';
    chip.dataset.ratio = String(value);
    chip.addEventListener('click', () => {
      state.ratio = value;
      ratioInput.value = String(value);
      ratioOut.textContent = `${value.toFixed(2)}×`;
      updateChipState();
      markStale();
    });
    chips.append(chip);
  }
  const ratioField = element('label');
  ratioField.append(document.createTextNode('放慢倍率（1.25–2.00）'), ratioRow, chips);

  controls.append(startField, endField, ratioField, selectionOut);
  card.append(controls);

  const canvas = element('canvas');
  canvas.id = 'slow-track';
  canvas.className = 'slow-track';
  card.append(canvas);

  // ---- Seek scrubber (shared position surface for both modes) ----
  const seekRow = element('div');
  seekRow.className = 'seek-row';
  const seekCur = element('span', '0.000 s');
  seekCur.id = 'slow-seek-current';
  const seek = document.createElement('input');
  seek.type = 'range';
  seek.id = 'slow-seek';
  seek.min = '0';
  seek.max = String(sourceDuration);
  seek.step = '0.001';
  seek.value = '0';
  seek.setAttribute('aria-label', '试听位置拖动（按当前模式时标）');
  const seekDur = element('span', `${sourceDuration.toFixed(3)} s`);
  seekDur.id = 'slow-seek-duration';
  seekRow.append(seekCur, seek, seekDur);
  card.append(seekRow);

  // ---- Actions / status / meta ----
  const actions = element('div');
  actions.className = 'slow-actions';
  const generateBtn = element('button', '生成慢练稿');
  generateBtn.id = 'slow-generate';
  generateBtn.type = 'button';
  generateBtn.className = 'primary';
  const downloadBtn = element('button', '下载慢练稿 WAV（发给学生）');
  downloadBtn.id = 'slow-download';
  downloadBtn.type = 'button';
  downloadBtn.disabled = true;
  const statusEl = element('span', '设置切点与倍率后点击生成');
  statusEl.id = 'slow-status';
  statusEl.setAttribute('role', 'status');
  actions.append(generateBtn, downloadBtn, statusEl);
  card.append(actions);

  const meta = element('p', '');
  meta.id = 'slow-meta';
  meta.className = 'slow-meta';
  card.append(meta);

  // ---- Mode switch + players ----
  const switchRow = element('div');
  switchRow.className = 'mode-switch';
  switchRow.setAttribute('role', 'group');
  switchRow.setAttribute('aria-label', '试听模式');
  const modeOriginalBtn = element('button', '原录音');
  modeOriginalBtn.id = 'slow-mode-original';
  modeOriginalBtn.type = 'button';
  modeOriginalBtn.setAttribute('aria-pressed', 'true');
  const modeSlowBtn = element('button', '慢练稿');
  modeSlowBtn.id = 'slow-mode-slow';
  modeSlowBtn.type = 'button';
  modeSlowBtn.setAttribute('aria-pressed', 'false');
  switchRow.append(modeOriginalBtn, modeSlowBtn);
  card.append(switchRow);

  const paneOriginal = element('div');
  paneOriginal.className = 'audio-pane';
  paneOriginal.id = 'slow-pane-original';
  const audioOriginal = element('audio');
  audioOriginal.id = 'slow-audio-original';
  audioOriginal.controls = true;
  audioOriginal.preload = 'metadata';
  audioOriginal.src = `data:audio/wav;base64,${wav}`;
  paneOriginal.append(audioOriginal);

  const paneSlow = element('div');
  paneSlow.className = 'audio-pane';
  paneSlow.id = 'slow-pane-slow';
  paneSlow.hidden = true;
  const audioSlow = element('audio');
  audioSlow.id = 'slow-audio-slow';
  audioSlow.controls = true;
  audioSlow.preload = 'metadata';
  const slowHint = element('p', '生成慢练稿后，这里试听的就是下载的同一份 WAV。');
  slowHint.className = 'hint';
  paneSlow.append(audioSlow, slowHint);
  card.append(paneOriginal, paneSlow);

  // ---- Preserved pitch table with source-time jumps ----
  const notesBox = element('div');
  notesBox.className = 'slow-notes';
  notesBox.append(element('h4', '原音准表 · 原录音时标'));
  notesBox.append(element('p', '点击音符名，慢练稿会按表中记录的源位置跳到对应的成品位置。'));
  const tableWrap = element('div');
  tableWrap.className = 'scroll';
  const table = document.createElement('table');
  const thead = table.createTHead().insertRow();
  for (const head of ['音符', '源开始 (s)', '源结束 (s)', '平均音分', '慢练定位']) {
    const th = element('th', head);
    th.scope = 'col';
    thead.append(th);
  }
  const tbody = table.createTBody();
  if (!notes.length) {
    const row = tbody.insertRow();
    const cell = row.insertCell();
    cell.colSpan = 5;
    cell.textContent = '未检测到稳定音符；仍可在轨道上选段生成。';
  }
  for (const note of notes) {
    const row = tbody.insertRow();
    const labelCell = row.insertCell();
    const jump = element('button', note.label);
    jump.type = 'button';
    jump.className = 'note-jump';
    jump.dataset.sourceTime = String(note.start);
    jump.dataset.noteLabel = note.label;
    jump.title = `按表中源位置 ${note.start.toFixed(3)} s 跳到慢练稿`;
    jump.addEventListener('click', () => jumpToSource(note.start));
    labelCell.append(jump);
    row.insertCell().textContent = note.start.toFixed(3);
    row.insertCell().textContent = note.end.toFixed(3);
    row.insertCell().textContent = note.bias.toFixed(1);
    const actionCell = row.insertCell();
    const locate = element('button', `定位 ${note.label}`);
    locate.type = 'button';
    locate.className = 'note-locate';
    locate.dataset.sourceTime = String(note.start);
    locate.addEventListener('click', () => jumpToSource(note.start));
    actionCell.append(locate);
  }
  tableWrap.append(table);
  notesBox.append(tableWrap);
  card.append(notesBox);

  // ---- Track ----
  const track = new SelectionTrack(canvas, {
    info,
    frames,
    notes,
    cuts: state.cuts,
    onChange: cuts => {
      state.cuts = cuts;
      syncCutFields();
      markStale();
    },
    onScrub: seconds => seekToSource(seconds)
  });

  // ---- UI sync helpers ----
  function syncCutFields() {
    startInput.value = String(state.cuts.start);
    endInput.value = String(state.cuts.end);
    startTimeOut.textContent = `${(state.cuts.start / info.rate).toFixed(4)} s`;
    endTimeOut.textContent = `${(state.cuts.end / info.rate).toFixed(4)} s`;
    selectionOut.textContent = `选区 ${state.cuts.end - state.cuts.start} 帧 ≈ ${((state.cuts.end - state.cuts.start) / info.rate).toFixed(4)} s`;
  }
  function updateChipState() {
    chips.querySelectorAll('button').forEach(btn => {
      btn.classList.toggle('active', Math.abs(Number(btn.dataset.ratio) - state.ratio) < 1e-9);
    });
  }
  syncCutFields();
  updateChipState();

  function setStatus(text, error = false) {
    statusEl.textContent = text;
    statusEl.classList.toggle('error', error);
  }
  function paramsKey() {
    return `${state.cuts.start}:${state.cuts.end}:${state.ratio.toFixed(2)}`;
  }
  // The preview/download always belong to the last generated request; warn
  // when the frame cuts or ratio have moved since that draft was built.
  function markStale() {
    if (state.draft && paramsKey() !== state.lastKey) {
      setStatus('切点或倍率已修改，点击「生成慢练稿」更新试听与下载');
    }
  }

  function seekAudio(audio, time) {
    const apply = () => {
      try {
        audio.currentTime = time;
      } catch {
        /* metadata not ready */
      }
    };
    if (audio.readyState >= 1) apply();
    else audio.addEventListener('loadedmetadata', apply, { once: true });
  }

  function sourceDurationSeconds() {
    return info.frames / info.rate;
  }
  function productDurationSeconds() {
    return state.map ? state.map.outputFrames / state.map.rate : sourceDurationSeconds();
  }

  function updateSeekReadout() {
    const value = Number(seek.value);
    seekCur.textContent = `${value.toFixed(3)} s`;
  }

  function configureSeek() {
    if (state.mode === 'slow' && state.map) {
      seek.max = String(productDurationSeconds());
      seek.step = '0.001';
      seek.value = String(Number.isFinite(audioSlow.currentTime) ? audioSlow.currentTime : sourceToProductTime(state.sourceTime, state.map));
      seekDur.textContent = `${productDurationSeconds().toFixed(3)} s（成品）`;
    } else {
      seek.max = String(sourceDurationSeconds());
      seek.step = '0.0001';
      seek.value = String(state.sourceTime);
      seekDur.textContent = `${sourceDurationSeconds().toFixed(3)} s（原录音）`;
    }
    updateSeekReadout();
  }

  function seekToSource(time) {
    const t = Math.max(0, Math.min(sourceDurationSeconds(), time));
    state.sourceTime = t;
    track.setPlayhead(t);
    if (state.mode === 'slow' && state.map) {
      seekAudio(audioSlow, sourceToProductTime(t, state.map));
    } else {
      seekAudio(audioOriginal, t);
    }
    if (!scrubbing) seek.value = String(t);
    updateSeekReadout();
  }

  function seekToProduct(time) {
    if (!state.map) return;
    const t = Math.max(0, Math.min(productDurationSeconds(), time));
    state.sourceTime = productToSourceTime(t, state.map);
    track.setPlayhead(state.sourceTime);
    seekAudio(audioSlow, t);
    if (!scrubbing) seek.value = String(t);
    updateSeekReadout();
  }

  let scrubbing = false;
  seek.addEventListener('pointerdown', () => { scrubbing = true; });
  seek.addEventListener('change', () => { scrubbing = false; });
  seek.addEventListener('input', () => {
    const value = Number(seek.value);
    if (state.mode === 'slow' && state.map) seekToProduct(value);
    else seekToSource(value);
  });

  // Native player drags update the canonical source position.
  audioOriginal.addEventListener('seeked', () => {
    state.sourceTime = audioOriginal.currentTime || 0;
    track.setPlayhead(state.sourceTime);
    if (state.mode === 'original') { seek.value = String(state.sourceTime); updateSeekReadout(); }
  });
  audioOriginal.addEventListener('timeupdate', () => {
    if (state.mode !== 'original') return;
    state.sourceTime = audioOriginal.currentTime || 0;
    track.setPlayhead(state.sourceTime);
    if (!scrubbing) { seek.value = String(state.sourceTime); updateSeekReadout(); }
  });
  audioSlow.addEventListener('seeked', () => {
    if (!state.map) return;
    state.sourceTime = productToSourceTime(audioSlow.currentTime || 0, state.map);
    track.setPlayhead(state.sourceTime);
    if (state.mode === 'slow') { seek.value = String(audioSlow.currentTime); updateSeekReadout(); }
  });
  audioSlow.addEventListener('timeupdate', () => {
    if (state.mode !== 'slow' || !state.map) return;
    state.sourceTime = productToSourceTime(audioSlow.currentTime || 0, state.map);
    track.setPlayhead(state.sourceTime);
    if (!scrubbing) { seek.value = String(audioSlow.currentTime || 0); updateSeekReadout(); }
  });

  // ---- Mode switching with shared performance position ----
  function setMode(next, { play = false } = {}) {
    if (next === state.mode) {
      if (play) activeAudio().play().catch(() => {});
      return;
    }
    if (next === 'slow' && !state.map) {
      setStatus('请先生成慢练稿，再切换到慢练模式', true);
      return;
    }
    const previous = activeAudio();
    const wasPlaying = !previous.paused;
    if (state.mode === 'slow' && state.map) {
      state.sourceTime = productToSourceTime(previous.currentTime || 0, state.map);
    } else {
      state.sourceTime = previous.currentTime || 0;
    }
    previous.pause();

    state.mode = next;
    paneOriginal.hidden = next !== 'original';
    paneSlow.hidden = next !== 'slow';
    modeOriginalBtn.setAttribute('aria-pressed', String(next === 'original'));
    modeSlowBtn.setAttribute('aria-pressed', String(next === 'slow'));

    if (next === 'slow') {
      const target = sourceToProductTime(state.sourceTime, state.map);
      seekAudio(audioSlow, target);
      track.setPlayhead(state.sourceTime);
      configureSeek();
      if (play || wasPlaying) audioSlow.play().catch(() => {});
    } else {
      seekAudio(audioOriginal, state.sourceTime);
      track.setPlayhead(state.sourceTime);
      configureSeek();
      if (play || wasPlaying) audioOriginal.play().catch(() => {});
    }
  }

  function activeAudio() {
    return state.mode === 'slow' ? audioSlow : audioOriginal;
  }

  modeOriginalBtn.addEventListener('click', () => setMode('original'));
  modeSlowBtn.addEventListener('click', () => setMode('slow'));

  // ---- Frame / ratio inputs ----
  startInput.addEventListener('input', () => {
    const value = Number(startInput.value);
    if (!Number.isFinite(value)) return;
    state.cuts.start = Math.max(0, Math.min(state.cuts.end - 1, clampFrame(value, info.frames)));
    track.setCuts(state.cuts);
    syncCutFields();
    markStale();
  });
  endInput.addEventListener('input', () => {
    const value = Number(endInput.value);
    if (!Number.isFinite(value)) return;
    state.cuts.end = Math.max(state.cuts.start + 1, Math.min(info.frames, clampFrame(value, info.frames)));
    track.setCuts(state.cuts);
    syncCutFields();
    markStale();
  });
  ratioInput.addEventListener('input', () => {
    state.ratio = Math.max(1.25, Math.min(2, Number(ratioInput.value) || 1.5));
    ratioOut.textContent = `${state.ratio.toFixed(2)}×`;
    updateChipState();
    markStale();
  });

  // ---- Generation (one draft feeds both preview and download) ----
  async function generate({ userInitiated = false } = {}) {
    const requestId = ++state.generating;
    generateBtn.disabled = true;
    setStatus('正在生成慢练稿…');
    try {
      const data = await stretch({
        wav,
        startFrame: state.cuts.start,
        endFrame: state.cuts.end,
        ratio: state.ratio
      });
      if (requestId !== state.generating || !card.isConnected) return data;
      const bytes = base64ToBytes(data.wav);
      const blob = new Blob([bytes], { type: 'audio/wav' });
      if (state.draft) URL.revokeObjectURL(state.draft.url);
      const url = URL.createObjectURL(blob);
      state.draft = { blob, url };
      state.map = data;
      state.lastKey = paramsKey();
      audioSlow.src = url;
      audioSlow.load();
      downloadBtn.disabled = false;
      meta.textContent =
        `成品 ${data.outputFrames.toLocaleString('en-US')} 帧 · ${data.rate} Hz · 单声道 PCM16；` +
        `选区源帧 ${data.selectedFrames} × ${data.ratio.toFixed(2)} → 选区成品 ${data.stretchFrames} 帧（半帧向上取整）；` +
        `成品总时长 ${(data.outputFrames / data.rate).toFixed(3)} s。试听与下载使用同一份慢练稿。`;
      setStatus(`慢练稿已生成：${data.outputFrames} 帧（${(data.outputFrames / data.rate).toFixed(3)} 秒）`);
      configureSeek();
      exposeHook();
      if (userInitiated) setMode('slow', { play: true });
      return data;
    } catch (error) {
      setStatus(error.message || String(error), true);
      throw error;
    } finally {
      if (requestId === state.generating) generateBtn.disabled = false;
    }
  }

  generateBtn.addEventListener('click', () => {
    generate({ userInitiated: true }).catch(() => {});
  });

  downloadBtn.addEventListener('click', () => {
    if (!state.draft) return;
    const name = `slow-practice_${state.cuts.start}-${state.cuts.end}_${state.ratio.toFixed(2)}x.wav`;
    downloadBlob(name, state.draft.blob);
  });

  async function jumpToSource(sourceTime) {
    try {
      if (!state.map) await generate();
      setMode('slow', { play: false });
      const target = sourceToProductTime(sourceTime, state.map);
      seekAudio(audioSlow, target);
      seek.value = String(target);
      updateSeekReadout();
      audioSlow.play().catch(() => {});
      setStatus(`已按音准表记录的源位置 ${Number(sourceTime).toFixed(3)} s 跳到慢练稿 ${target.toFixed(3)} s`);
    } catch {
      /* error already reported by generate */
    }
  }

  // ---- Automation / verification hook (read-only mapping + controls) ----
  function exposeHook() {
    window.__pitchRailSlow = {
      get map() { return state.map ? { ...state.map } : null; },
      get draftReady() { return Boolean(state.draft); },
      get mode() { return state.mode; },
      state: () => ({
        cuts: { ...state.cuts },
        ratio: state.ratio,
        mode: state.mode,
        sourceTime: state.sourceTime,
        map: state.map ? { ...state.map } : null
      }),
      sourceToProduct: t => (state.map ? sourceToProductTime(t, state.map) : null),
      productToSource: t => (state.map ? productToSourceTime(t, state.map) : null),
      seekSource: t => seekToSource(t),
      seekProduct: t => seekToProduct(t),
      setMode: next => setMode(next),
      generate: () => generate()
    };
  }
  exposeHook();
  configureSeek();

  // Auto-build the suggested draft (the 4 s trial preset on first load).
  if (preset && preset.startFrame != null && preset.endFrame != null) {
    generate().catch(() => {});
  }

  card.slowController = { track, state, generate, setMode };
  return card;
}

function numberInput(id, label, min, max, value) {
  const input = document.createElement('input');
  input.type = 'number';
  input.id = id;
  input.min = String(min);
  input.max = String(max);
  input.step = '1';
  input.value = String(value);
  input.required = true;
  input.setAttribute('aria-label', label);
  return input;
}
