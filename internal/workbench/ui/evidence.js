import { element } from './dom.js';
import { parseWavBase64, modeForNote, channelLabel, clampSeconds } from './wav-pcm.js';

const CANVAS_W = 960;
const CANVAS_H = 172;
const PAD_L = 60;
const PAD_R = 12;
const LANE_TOP = 30;
const LANE_H = 52;
const LANE_GAP = 18;
const AXIS_Y = 150;
const PEAK_COLS = 1000;

// EvidenceEngine plays the ORIGINAL decoded PCM samples of each microphone.
// The three modes share one timeline position; switching mode swaps the
// source buffer but never resets the recording position.
class EvidenceEngine {
  constructor(pcm) {
    this.pcm = pcm;
    this.ctx = null;
    this.buffers = {};
    this.mode = pcm.channels >= 2 ? 'stereo' : 'stereo';
    this.offset = 0;
    this.playing = false;
    this.source = null;
    this.startedAt = 0;
    this.onState = null;
  }

  get duration() {
    return this.pcm.duration;
  }

  ensureContext() {
    if (!this.ctx) {
      const Ctor = window.AudioContext || window.webkitAudioContext;
      if (!Ctor) throw new Error('当前浏览器不支持 Web Audio');
      this.ctx = new Ctor();
      const { rate, samples, channels } = this.pcm;
      const build = lists => {
        const buffer = this.ctx.createBuffer(lists.length, samples[0].length, rate);
        lists.forEach((arr, i) => buffer.copyToChannel(arr, i));
        return buffer;
      };
      this.buffers.stereo = channels === 2 ? build([samples[0], samples[1]]) : build([samples[0]]);
      if (channels === 2) {
        this.buffers.left = build([samples[0]]);
        this.buffers.right = build([samples[1]]);
      }
    }
    if (this.ctx.state === 'suspended') this.ctx.resume().catch(() => {});
  }

  position() {
    if (this.playing && this.ctx) {
      return clampSeconds(this.offset + (this.ctx.currentTime - this.startedAt), this.duration);
    }
    return this.offset;
  }

  currentBuffer() {
    return this.buffers[this.mode] || this.buffers.stereo;
  }

  stopSource() {
    if (this.source) {
      const source = this.source;
      this.source = null;
      source.onended = null;
      try {
        source.stop();
      } catch {
        // already stopped
      }
    }
  }

  startSource(at) {
    this.ensureContext();
    this.stopSource();
    const source = this.ctx.createBufferSource();
    source.buffer = this.currentBuffer();
    source.connect(this.ctx.destination);
    source.onended = () => {
      if (this.source === source) {
        this.playing = false;
        this.offset = this.duration;
        this.source = null;
        this.onState?.();
      }
    };
    source.start(0, clampSeconds(at, this.duration));
    this.source = source;
    this.startedAt = this.ctx.currentTime;
    this.offset = at;
  }

  play() {
    this.ensureContext();
    if (this.offset >= this.duration - 0.02) this.offset = 0;
    this.playing = true;
    this.startSource(this.offset);
    this.onState?.();
  }

  pause() {
    this.offset = this.position();
    this.playing = false;
    this.stopSource();
    this.onState?.();
  }

  toggle() {
    if (this.playing) this.pause();
    else this.play();
  }

  seek(t) {
    this.offset = clampSeconds(t, this.duration);
    if (this.playing) this.startSource(this.offset);
    this.onState?.();
  }

  // Switching 原立体声 / 左路 / 右路 keeps the same recording position.
  // Mode state is validated against the PCM channels, not the lazily built
  // AudioBuffers, so selecting a note before the first play still targets the
  // note's own microphone.
  setMode(mode) {
    const available = this.pcm.channels >= 2 ? ['stereo', 'left', 'right'] : ['stereo'];
    if (!available.includes(mode)) return;
    const pos = this.position();
    this.mode = mode;
    this.offset = pos;
    if (this.playing) this.startSource(pos);
    this.onState?.();
  }
}

function buildPeaks(pcm) {
  const peaks = pcm.samples.map(arr => {
    const min = new Float32Array(PEAK_COLS);
    const max = new Float32Array(PEAK_COLS);
    const colLen = arr.length / PEAK_COLS;
    for (let c = 0; c < PEAK_COLS; c++) {
      const s = Math.floor(c * colLen);
      const e = Math.min(arr.length, Math.floor((c + 1) * colLen) + 1);
      let lo = 0;
      let hi = 0;
      for (let i = s; i < e; i++) {
        const v = arr[i];
        if (v < lo) lo = v;
        if (v > hi) hi = v;
      }
      min[c] = lo;
      max[c] = hi;
    }
    return { min, max };
  });
  return peaks;
}

function xForTime(t, duration) {
  return PAD_L + (clampSeconds(t, duration) / duration) * (CANVAS_W - PAD_L - PAD_R);
}

export function createEvidencePanel(wavBase64, data) {
  const pcm = parseWavBase64(wavBase64);
  const duration = pcm.duration;
  const engine = new EvidenceEngine(pcm);
  const peaks = buildPeaks(pcm);
  const notes = data.notes || [];
  const marks = data.marks || [];
  let activeNote = -1;
  let draggingSeek = false;
  let lastPlayLabel = '';

  const root = element('div');
  root.className = 'evidence';
  root.dataset.evidence = 'panel';
  root.dataset.channels = String(pcm.channels);
  root.dataset.mode = 'stereo';
  root.dataset.activeNote = '-1';
  root.dataset.playing = 'false';
  root.dataset.position = '0';

  root.append(element('h3', '证据试听 · 双话筒原始样点'));
  const intro = element('p', '每个连续音符都标注了真正支撑音高估计的话筒。可从音符标出的源位置试听该话筒的原始样点；在“原立体声 / 左话筒 / 右话筒”之间切换时保持同一录音位置，音符归属按音符独立判定，不沿用上一音。');
  intro.className = 'ev-intro';
  root.append(intro);

  // Transport
  const transport = element('div');
  transport.className = 'ev-transport';
  const playBtn = element('button', '▶ 播放');
  playBtn.type = 'button';
  playBtn.id = 'ev-play';
  playBtn.className = 'ev-play';
  playBtn.setAttribute('aria-label', '播放或暂停证据试听');
  const timeLabel = element('output', '0.00 / ' + duration.toFixed(2) + ' s');
  timeLabel.id = 'ev-time';
  timeLabel.className = 'ev-time';
  const seek = element('input');
  seek.type = 'range';
  seek.id = 'ev-seek';
  seek.min = '0';
  seek.max = String(duration);
  seek.step = '0.01';
  seek.value = '0';
  seek.className = 'ev-seek';
  seek.setAttribute('aria-label', '录音位置（秒）');
  transport.append(playBtn, timeLabel, seek);
  root.append(transport);

  // Mode switch
  const modeBar = element('div');
  modeBar.className = 'ev-modes';
  modeBar.setAttribute('role', 'group');
  modeBar.setAttribute('aria-label', '试听来源切换（切换不改变录音位置）');
  const modeDefs = [
    ['stereo', '原立体声'],
    ['left', '左话筒 L'],
    ['right', '右话筒 R']
  ];
  const modeButtons = {};
  for (const [mode, label] of modeDefs) {
    const btn = element('button', label);
    btn.type = 'button';
    btn.id = 'ev-mode-' + mode;
    btn.className = 'ev-mode-btn';
    btn.dataset.mode = mode;
    btn.setAttribute('aria-pressed', mode === 'stereo' ? 'true' : 'false');
    if ((mode === 'left' || mode === 'right') && pcm.channels < 2) btn.disabled = true;
    btn.addEventListener('click', () => {
      engine.setMode(mode);
      syncModeButtons();
      setStatus('已切换到「' + channelLabel(mode) + '」，录音位置保持在 ' + engine.position().toFixed(2) + ' s。');
    });
    modeButtons[mode] = btn;
    modeBar.append(btn);
  }
  root.append(modeBar);

  const status = element('div', pcm.channels >= 2
    ? '当前为原立体声：左右叠听在等幅反相时可能抵消持续音，可切换到实际支撑估计的那一路核对。'
    : '当前为单声道 WAV，只有一路原始样点。');
  status.className = 'ev-status';
  status.id = 'ev-status';
  root.append(status);

  // Dual-lane timeline
  const canvasWrap = element('div');
  canvasWrap.className = 'ev-canvas-wrap';
  const canvas = element('canvas');
  canvas.id = 'ev-timeline';
  canvas.width = CANVAS_W;
  canvas.height = CANVAS_H;
  canvas.setAttribute('role', 'img');
  canvas.setAttribute('aria-label', '双声道波形与音符、爆音、失联标记时间线，点击可定位');
  canvasWrap.append(canvas);
  root.append(canvasWrap);
  const legend = element('div');
  legend.className = 'ev-legend';
  legend.innerHTML = '<span class="lg lg-l"></span>左路 L 原始样点<span class="lg lg-r"></span>右路 R 原始样点<span class="lg lg-note"></span>音符区间<span class="lg lg-click"></span>待核爆音<span class="lg lg-loss"></span>信号失联';
  root.append(legend);

  // Mark / review buttons
  const marksBox = element('div');
  marksBox.className = 'ev-marks';
  if (marks.length === 0) {
    marksBox.append(element('span', '未发现爆音或通道失联标记。'));
  }
  for (const mark of marks) {
    const btn = element('button');
    btn.type = 'button';
    btn.className = 'ev-mark-btn ev-mark-' + mark.kind;
    const where = mark.channel === 'left' ? '左路' : mark.channel === 'right' ? '右路' : '该路';
    const tag = mark.kind === 'click' ? '⚠ 待核爆音' : '通道失联';
    btn.textContent = tag + ' · ' + where + ' · ' + mark.start.toFixed(2) + ' s';
    btn.title = mark.message;
    btn.setAttribute('aria-label', mark.message + '；点击从该标记位置播放对应话筒原始样点');
    btn.dataset.markStart = String(mark.start);
    btn.addEventListener('click', () => playMark(mark));
    marksBox.append(btn);
  }
  root.append(marksBox);

  const ctx2d = canvas.getContext('2d');

  function setStatus(text) {
    status.textContent = text;
  }

  function syncModeButtons() {
    for (const [mode, btn] of Object.entries(modeButtons)) {
      btn.setAttribute('aria-pressed', engine.mode === mode ? 'true' : 'false');
    }
    root.dataset.mode = engine.mode;
  }

  function syncTransport() {
    const label = engine.playing ? '⏸ 暂停' : '▶ 播放';
    if (label !== lastPlayLabel) {
      playBtn.textContent = label;
      lastPlayLabel = label;
    }
    root.dataset.playing = engine.playing ? 'true' : 'false';
  }

  function drawTimeline(pos) {
    const g = ctx2d;
    g.clearRect(0, 0, CANVAS_W, CANVAS_H);
    g.fillStyle = '#0d161a';
    g.fillRect(0, 0, CANVAS_W, CANVAS_H);

    // Note bands behind the lanes.
    notes.forEach((note, i) => {
      const x0 = xForTime(note.start, duration);
      const x1 = xForTime(Math.max(note.end, note.start + 0.05), duration);
      g.fillStyle = i === activeNote ? 'rgba(155,217,238,0.20)' : 'rgba(155,217,238,0.08)';
      g.fillRect(x0, LANE_TOP - 8, Math.max(2, x1 - x0), AXIS_Y - LANE_TOP + 6);
      g.strokeStyle = i === activeNote ? '#9bd9ee' : 'rgba(155,217,238,0.45)';
      g.lineWidth = i === activeNote ? 2 : 1;
      g.strokeRect(x0, LANE_TOP - 8, Math.max(2, x1 - x0), AXIS_Y - LANE_TOP + 6);
      g.fillStyle = i === activeNote ? '#d9f2fb' : '#9bd9ee';
      g.font = 'bold 13px system-ui';
      g.fillText(note.label + (note.review ? ' ⚠' : ''), x0 + 5, LANE_TOP + 4);
    });

    // Dead-channel suffix shading.
    for (const mark of marks) {
      if (mark.kind !== 'channel-lost') continue;
      const lane = mark.source === 1 ? 1 : 0;
      const y = LANE_TOP + lane * (LANE_H + LANE_GAP);
      const x0 = xForTime(mark.start, duration);
      const x1 = xForTime(mark.end, duration);
      g.fillStyle = 'rgba(255,120,96,0.16)';
      g.fillRect(x0, y, x1 - x0, LANE_H);
      g.strokeStyle = 'rgba(255,120,96,0.7)';
      g.setLineDash([5, 4]);
      g.beginPath();
      g.moveTo(x0, y);
      g.lineTo(x0, y + LANE_H);
      g.stroke();
      g.setLineDash([]);
    }

    // Waveform lanes from the raw samples.
    for (let c = 0; c < pcm.channels; c++) {
      const y = LANE_TOP + c * (LANE_H + LANE_GAP);
      const color = c === 0 ? '#7fc7e6' : '#e0a86a';
      g.fillStyle = '#101d22';
      g.fillRect(PAD_L, y, CANVAS_W - PAD_L - PAD_R, LANE_H);
      g.strokeStyle = 'rgba(255,255,255,0.10)';
      g.beginPath();
      g.moveTo(PAD_L, y + LANE_H / 2);
      g.lineTo(CANVAS_W - PAD_R, y + LANE_H / 2);
      g.stroke();
      const pk = peaks[c];
      const mid = y + LANE_H / 2;
      const half = LANE_H / 2 - 3;
      g.strokeStyle = color;
      g.lineWidth = 1;
      g.beginPath();
      for (let col = 0; col < PEAK_COLS; col++) {
        const x = PAD_L + (col / PEAK_COLS) * (CANVAS_W - PAD_L - PAD_R);
        const yLo = mid - pk.min[col] * half;
        const yHi = mid - pk.max[col] * half;
        g.moveTo(x, yLo);
        g.lineTo(x, yHi);
      }
      g.stroke();
      g.fillStyle = color;
      g.font = 'bold 12px system-ui';
      g.fillText(c === 0 ? 'L' : 'R', 14, y + LANE_H / 2 + 4);
    }
    if (pcm.channels === 1) {
      g.fillStyle = '#7fc7e6';
      g.font = 'bold 12px system-ui';
      g.fillText('M', 14, LANE_TOP + LANE_H / 2 + 4);
    }

    // Click markers.
    for (const mark of marks) {
      if (mark.kind !== 'click') continue;
      const x = xForTime(mark.time || mark.start, duration);
      const lane = mark.source === 1 ? 1 : 0;
      const y = LANE_TOP + lane * (LANE_H + LANE_GAP);
      g.strokeStyle = '#ffb84d';
      g.lineWidth = 1.5;
      g.setLineDash([4, 3]);
      g.beginPath();
      g.moveTo(x, LANE_TOP - 8);
      g.lineTo(x, AXIS_Y + 4);
      g.stroke();
      g.setLineDash([]);
      g.fillStyle = '#ffb84d';
      g.beginPath();
      g.moveTo(x, y - 2);
      g.lineTo(x - 6, y - 10);
      g.lineTo(x + 6, y - 10);
      g.closePath();
      g.fill();
    }

    // Time axis.
    g.fillStyle = '#c6d0cc';
    g.font = '12px system-ui';
    for (let k = 0; k <= 4; k++) {
      const t = (duration * k) / 4;
      const x = xForTime(t, duration);
      g.fillText(t.toFixed(1) + 's', x - 12, AXIS_Y + 16);
    }

    // Playhead.
    const px = xForTime(pos, duration);
    g.strokeStyle = '#f4f7f2';
    g.lineWidth = 2;
    g.beginPath();
    g.moveTo(px, LANE_TOP - 10);
    g.lineTo(px, AXIS_Y + 6);
    g.stroke();
    g.fillStyle = '#f4f7f2';
    g.beginPath();
    g.arc(px, LANE_TOP - 10, 4, 0, Math.PI * 2);
    g.fill();
  }

  function frameLoop() {
    const pos = engine.position();
    syncTransport();
    if (!draggingSeek) seek.value = String(pos.toFixed(2));
    timeLabel.textContent = pos.toFixed(2) + ' / ' + duration.toFixed(2) + ' s';
    root.dataset.position = pos.toFixed(3);
    drawTimeline(pos);
    requestAnimationFrame(frameLoop);
  }
  requestAnimationFrame(frameLoop);

  playBtn.addEventListener('click', () => {
    engine.toggle();
    syncModeButtons();
  });
  seek.addEventListener('input', () => {
    draggingSeek = true;
    engine.seek(Number(seek.value));
  });
  seek.addEventListener('change', () => {
    draggingSeek = false;
  });

  function seekFromPointer(event) {
    const rect = canvas.getBoundingClientRect();
    const internalX = ((event.clientX - rect.left) / rect.width) * CANVAS_W;
    const t = ((internalX - PAD_L) / (CANVAS_W - PAD_L - PAD_R)) * duration;
    engine.seek(clampSeconds(t, duration));
  }
  canvas.addEventListener('pointerdown', event => {
    canvas.setPointerCapture?.(event.pointerId);
    draggingSeek = true;
    seekFromPointer(event);
  });
  canvas.addEventListener('pointermove', event => {
    if (draggingSeek && event.buttons === 1) seekFromPointer(event);
  });
  const endDrag = () => { draggingSeek = false; };
  canvas.addEventListener('pointerup', endDrag);
  canvas.addEventListener('pointercancel', endDrag);

  engine.onState = () => syncModeButtons();

  function selectNote(index) {
    const note = notes[index];
    if (!note) return;
    activeNote = index;
    root.dataset.activeNote = String(index);
    const mode = modeForNote(note, pcm.channels);
    engine.setMode(mode);
    engine.seek(note.start);
    engine.play();
    syncModeButtons();
    const side = note.channel === 'left' ? '左话筒 R' : note.channel === 'right' ? '右话筒 R' : '单声道';
    let text = '音符 ' + note.label + '（' + note.start.toFixed(2) + '–' + note.end.toFixed(2) + ' s）的音高估计由「' + side + '」实际支撑；正从标出的源位置 ' + note.start.toFixed(2) + ' s 播放该话筒原始样点。';
    if (note.review && note.reviewRanges?.length) {
      const rr = note.reviewRanges[0];
      text += ' 区间内 ' + rr.start.toFixed(2) + ' s 处有' + (rr.kind === 'click' ? '短爆音，标记为待核' : '缺陷') + '。';
    }
    setStatus(text);
  }

  function playMark(mark) {
    const mode = mark.channel === 'left' ? 'left' : mark.channel === 'right' ? 'right' : 'stereo';
    activeNote = notes.findIndex(n => n.label === mark.note);
    root.dataset.activeNote = String(activeNote);
    engine.setMode(mode);
    engine.seek(mark.time || mark.start);
    engine.play();
    syncModeButtons();
    setStatus(mark.message + ' 已从标记位置 ' + (mark.time || mark.start).toFixed(2) + ' s 播放「' + channelLabel(mode) + '」原始样点。');
  }

  return { element: root, selectNote, playMark, setMode: mode => engine.setMode(mode) };
}
