import { element } from './dom.js';
import { parseWavBase64, encodeWavPCM16, clampSeconds } from './pcm.js';
import { download } from './download.js';

const CANVAS_W = 960;
const CANVAS_H = 182;
const PAD_L = 58;
const PAD_R = 12;
const ORIG_TOP = 22;
const ORIG_H = 52;
const REF_TOP = 92;
const REF_H = 52;
const AXIS_Y = 168;
const PEAK_COLS = 900;
const FADE = 0.008;
const LOOKAHEAD = FADE * 2 + 0.004;

const MODE_LABELS = {
  original: '原声',
  reference: '参考声',
  both: '原声 + 参考叠放'
};

function channelPeaks(samples) {
  const min = new Float32Array(PEAK_COLS);
  const max = new Float32Array(PEAK_COLS);
  const colLen = samples.length / PEAK_COLS;
  for (let c = 0; c < PEAK_COLS; c++) {
    const s = Math.floor(c * colLen);
    const e = Math.min(samples.length, Math.floor((c + 1) * colLen) + 1);
    let lo = 0;
    let hi = 0;
    for (let i = s; i < e; i++) {
      const v = samples[i];
      if (v < lo) lo = v;
      if (v > hi) hi = v;
    }
    min[c] = lo;
    max[c] = hi;
  }
  return { min, max };
}

function xForTime(t, duration) {
  return PAD_L + (clampSeconds(t, duration) / duration) * (CANVAS_W - PAD_L - PAD_R);
}

// ListenEngine owns the single transport clock shared by the recording and
// the tuning reference. Position is always derived from one anchor
// (AudioContext time, recording time); seeking re-anchors that same clock and
// switching original/reference/overlay only changes gain, so no second,
// drifting playback clock is ever created. The reference is a pre-rendered
// mono track aligned sample-for-sample with the recording and split at note
// boundaries, so each note's reference can be switched at any moment.
class ListenEngine {
  constructor(pcm, reference, segments, flags) {
    this.pcm = pcm;
    this.reference = reference;
    this.segments = segments;
    this.flags = flags;
    this.ctx = null;
    this.mode = 'both';
    this.enabled = true;
    this.position = 0;
    this.playing = false;
    this.anchorCtx = 0;
    this.anchorPos = 0;
    this.active = [];
    this.segmentGains = [];
    this.segmentBuffers = [];
    this.onState = null;
  }

  get duration() {
    return this.pcm.duration;
  }

  get positionNow() {
    if (!this.playing || !this.ctx) return this.position;
    if (this.ctx.currentTime < this.anchorCtx) return this.anchorPos;
    return clampSeconds(this.anchorPos + (this.ctx.currentTime - this.anchorCtx), this.duration);
  }

  createContext() {
    const Ctor = window.AudioContext || window.webkitAudioContext;
    if (!Ctor) throw new Error('当前浏览器不支持 Web Audio');
    this.ctx = new Ctor();
    this.master = this.ctx.createGain();
    this.master.gain.value = 0;
    this.master.connect(this.ctx.destination);
    this.origGain = this.ctx.createGain();
    this.origGain.connect(this.master);
    this.refGain = this.ctx.createGain();
    this.refGain.connect(this.master);

    const { rate, samples, frames } = this.pcm;
    this.origBuffer = this.ctx.createBuffer(samples.length, frames, rate);
    samples.forEach((arr, i) => this.origBuffer.copyToChannel(arr, i));

    const refFrames = Math.min(frames, this.reference.samples[0].length);
    this.refBuffer = this.ctx.createBuffer(1, Math.max(1, refFrames), this.reference.rate);
    this.refBuffer.copyToChannel(this.reference.samples[0].subarray(0, refFrames), 0);
    this.buildSegments();
    this.applyMix(0);
  }

  ensureContext() {
    if (!this.ctx) this.createContext();
    if (this.ctx.state === 'suspended') this.ctx.resume().catch(() => {});
  }

  buildSegments() {
    this.segmentGains.forEach(node => {
      try {
        node.disconnect();
      } catch {
        // already disconnected
      }
    });
    this.segmentGains = [];
    this.segmentBuffers = [];
    const { rate, frames } = this.pcm;
    const ref = this.reference.samples[0];
    this.segments.forEach((seg, i) => {
      const startSample = Math.max(0, Math.round(seg.start * rate));
      const endSample = Math.min(frames, ref.length, Math.round(seg.end * rate));
      if (endSample - startSample < 2) {
        this.segmentBuffers.push(null);
        return;
      }
      const buffer = this.ctx.createBuffer(1, endSample - startSample, rate);
      buffer.copyToChannel(ref.subarray(startSample, endSample), 0);
      const gain = this.ctx.createGain();
      gain.gain.value = this.flags[i] ? 1 : 0;
      gain.connect(this.refGain);
      this.segmentBuffers.push({ buffer, gain, startSample, endSample });
      this.segmentGains.push(gain);
    });
  }

  applyMix(ramp) {
    if (!this.ctx) return;
    const target = this.mode === 'reference'
      ? { orig: 0, ref: 1 }
      : this.mode === 'original' ? { orig: 1, ref: 0 } : { orig: 1, ref: 1 };
    const now = this.ctx.currentTime;
    const glide = (param, value) => {
      param.cancelScheduledValues(now);
      param.setValueAtTime(param.value, now);
      if (ramp > 0) param.linearRampToValueAtTime(value, now + ramp);
      else param.setValueAtTime(value, now);
    };
    glide(this.origGain.gain, target.orig);
    glide(this.refGain.gain, this.enabled ? target.ref : 0);
  }

  setMode(mode) {
    if (!MODE_LABELS[mode]) return;
    this.mode = mode;
    this.applyMix(FADE * 2);
    this.onState?.();
  }

  setReferenceEnabled(on) {
    this.enabled = !!on;
    this.applyMix(FADE * 2);
    this.onState?.();
  }

  setNoteEnabled(index, on) {
    if (index < 0 || index >= this.flags.length) return;
    this.flags[index] = !!on;
    // The per-note gain is the live gate. It is always updated, whether or
    // not this note's reference buffer is built or currently scheduled, so a
    // switch made before the first play or during playback both take effect.
    if (this.ctx) {
      const built = this.segmentBuffers?.[index];
      if (built) {
        const gain = built.gain.gain;
        const now = this.ctx.currentTime;
        gain.cancelScheduledValues(now);
        gain.setValueAtTime(gain.value, now);
        gain.linearRampToValueAtTime(on ? 1 : 0, now + FADE);
      }
    }
    this.onState?.();
  }

  stopSources(when) {
    const stopAt = this.ctx ? (when ?? this.ctx.currentTime + FADE) : 0;
    this.active.forEach(source => {
      try {
        source.stop(stopAt);
      } catch {
        // already stopped
      }
    });
    this.active = [];
  }

  // begin starts both tracks at the same anchor and re-anchors the one shared
  // clock, so both always read the same source position. Reference notes
  // before the position stay off; the current note starts at its own offset
  // and later notes are scheduled at their own source times. Every start
  // always schedules a recording source, so the recording's own samples
  // define the audible extent: the client never invents a reference past the
  // end of the original.
  begin(position) {
    this.ensureContext();
    const anchor = clampSeconds(position, this.duration);
    const started = this.ctx.currentTime;
    this.anchorCtx = started + LOOKAHEAD;
    this.anchorPos = anchor;

    // Crossfade the junction: the outgoing material fades over FADE and is
    // stopped at the same instant the new position starts from silence, so a
    // restart, note change or seek cannot inject an extra click.
    const master = this.master.gain;
    master.cancelScheduledValues(started);
    master.setValueAtTime(master.value, started);
    master.linearRampToValueAtTime(0, started + FADE);
    master.setValueAtTime(0, this.anchorCtx);
    master.linearRampToValueAtTime(1, this.anchorCtx + FADE);
    this.stopSources(this.anchorCtx);
    this.applyMix(0);

    const orig = this.ctx.createBufferSource();
    orig.buffer = this.origBuffer;
    orig.connect(this.origGain);
    orig.start(this.anchorCtx, anchor);
    this.active.push(orig);

    // Every later note gets a scheduled reference source regardless of its
    // current switch: the per-note gain node is the live gate, so a note can
    // be turned on or off while the transport keeps running.
    this.segments.forEach((seg, i) => {
      const built = this.segmentBuffers[i];
      if (!built) return;
      if (seg.end <= anchor) return;
      let when = this.anchorCtx;
      let offset = 0;
      if (seg.start >= anchor) {
        when = this.anchorCtx + (seg.start - anchor);
      } else {
        offset = anchor - seg.start;
      }
      const source = this.ctx.createBufferSource();
      source.buffer = built.buffer;
      source.connect(built.gain);
      const startOffset = Math.min(offset, Math.max(0, built.buffer.duration - 0.0005));
      source.start(when, startOffset);
      this.active.push(source);
    });

    this.playing = true;
    this.onState?.();
  }

  play() {
    if (this.positionNow >= this.duration - 0.001) this.position = 0;
    this.begin(this.positionNow);
  }

  pause() {
    this.position = this.positionNow;
    this.playing = false;
    if (this.ctx) {
      const now = this.ctx.currentTime;
      this.master.gain.cancelScheduledValues(now);
      this.master.gain.setValueAtTime(this.master.gain.value, now);
      this.master.gain.linearRampToValueAtTime(0, now + FADE);
      this.stopSources(now + FADE);
    } else {
      this.stopSources();
    }
    this.onState?.();
  }

  toggle() {
    if (this.playing) this.pause();
    else this.play();
  }

  seek(t) {
    const target = clampSeconds(t, this.duration);
    if (this.playing) {
      this.begin(target);
    } else {
      this.position = target;
      this.onState?.();
    }
  }

  // finishIfDone ends playback exactly at the recording's end so the clock
  // never drifts past the source samples.
  finishIfDone() {
    if (!this.playing) return;
    if (this.positionNow >= this.duration - 1e-4) {
      this.position = this.duration;
      this.playing = false;
      const now = this.ctx ? this.ctx.currentTime : 0;
      if (this.ctx) {
        this.master.gain.cancelScheduledValues(now);
        this.master.gain.setValueAtTime(this.master.gain.value, now);
        this.master.gain.linearRampToValueAtTime(0, now + FADE);
      }
      this.stopSources(now + FADE);
      this.onState?.();
    }
  }

  // referenceSpan returns the reference samples for one note (or the whole
  // track) exactly as the service rendered them, aligned to the same source
  // sample indices the transport plays.
  referenceSpan(index) {
    const ref = this.reference.samples[0];
    const { rate, frames } = this.pcm;
    let startSample = 0;
    let endSample = Math.min(frames, ref.length);
    if (index !== undefined && this.segments[index]) {
      startSample = Math.max(0, Math.round(this.segments[index].start * rate));
      endSample = Math.min(frames, ref.length, Math.round(this.segments[index].end * rate));
    }
    const out = new Float32Array(Math.max(0, endSample - startSample));
    out.set(ref.subarray(startSample, endSample));
    return out;
  }

  // mixedSamples renders the current audition offline from the same decoded
  // source and reference arrays used for playback. A given source span
  // therefore yields the same reference span in playback and export.
  mixedSamples() {
    const { samples, frames, rate } = this.pcm;
    const ref = this.reference.samples[0];
    const gated = new Float32Array(frames);
    gated.set(ref.subarray(0, Math.min(frames, ref.length)));
    for (let i = 0; i < this.segments.length; i++) {
      if (this.flags[i]) continue;
      const startSample = Math.max(0, Math.round(this.segments[i].start * rate));
      const endSample = Math.min(frames, ref.length, Math.round(this.segments[i].end * rate));
      gated.fill(0, startSample, endSample);
    }
    const refWeight = this.enabled && this.mode !== 'original' ? 1 : 0;
    const origWeight = this.mode === 'reference' ? 0 : 1;
    return samples.map(channel => {
      const out = new Float32Array(frames);
      for (let i = 0; i < frames; i++) out[i] = channel[i] * origWeight + gated[i] * refWeight;
      return out;
    });
  }
}

function paintPeaks(ctx, peaks, top, height, color) {
  ctx.fillStyle = color;
  const width = CANVAS_W - PAD_L - PAD_R;
  for (let c = 0; c < PEAK_COLS; c++) {
    const x = PAD_L + (c / PEAK_COLS) * width;
    const y0 = top + height * (1 - (Math.min(1, peaks.max[c]) + 1) / 2);
    const y1 = top + height * (1 - (Math.max(-1, peaks.min[c]) + 1) / 2);
    ctx.fillRect(x, y0, Math.max(1, width / PEAK_COLS), Math.max(1, y1 - y0));
  }
}

export function createReferencePanel(wavBase64, data) {
  const pcm = parseWavBase64(wavBase64);
  const reference = parseWavBase64(data.referenceWav);
  const segments = data.reference || [];
  const flags = segments.map(() => true);
  const engine = new ListenEngine(pcm, reference, segments, flags);
  const originalPeaks = channelPeaks(pcm.samples[0]);
  const referencePeaks = channelPeaks(reference.samples[0]);
  let dragging = false;
  let resumeAfterDrag = false;

  const root = element('div');
  root.className = 'listen';
  root.id = 'listen';
  root.dataset.listen = 'panel';
  root.dataset.mode = engine.mode;
  root.dataset.playing = 'false';
  root.dataset.position = '0';
  root.dataset.notes = String(segments.length);
  root.dataset.referenceEnabled = 'true';

  root.append(element('h3', '调律参考试听'));
  const intro = element('p', '按连续音符开关调律参考，并在原声、参考声或两者叠放之间切换。参考只使用每个可信音符在当前 A4 基准下的目标音高，原演奏的音分起伏不会带到参考上；无声区与没有定音证据的区间参考保持无声。');
  intro.className = 'listen-intro';
  root.append(intro);

  const transport = element('div');
  transport.className = 'listen-transport';
  const playBtn = element('button', '▶ 播放');
  playBtn.type = 'button';
  playBtn.id = 'listen-play';
  playBtn.setAttribute('aria-label', '播放或暂停录音与调律参考');
  const timeLabel = element('output', `0.00 / ${pcm.duration.toFixed(2)} s`);
  timeLabel.id = 'listen-time';
  timeLabel.className = 'listen-time';
  const seek = element('input');
  seek.type = 'range';
  seek.id = 'listen-seek';
  seek.min = '0';
  seek.max = String(pcm.duration);
  seek.step = '0.005';
  seek.value = '0';
  seek.setAttribute('aria-label', '录音与参考共用的位置（秒）');
  transport.append(playBtn, timeLabel, seek);
  root.append(transport);

  const controls = element('div');
  controls.className = 'listen-controls';
  const modeBar = element('div');
  modeBar.className = 'listen-modes';
  modeBar.setAttribute('role', 'group');
  modeBar.setAttribute('aria-label', '试听内容（切换不改变播放时钟与录音位置）');
  const modeButtons = {};
  for (const [mode, label] of [['original', '原声'], ['reference', '参考声'], ['both', '两者叠放']]) {
    const btn = element('button', label);
    btn.type = 'button';
    btn.id = `listen-mode-${mode}`;
    btn.className = 'listen-mode-btn';
    btn.dataset.mode = mode;
    btn.setAttribute('aria-pressed', mode === engine.mode ? 'true' : 'false');
    btn.addEventListener('click', () => {
      engine.setMode(mode);
      syncMode();
      syncTransport();
      setStatus(`当前：${MODE_LABELS[mode]}，录音位置保持在 ${engine.positionNow.toFixed(2)} s。`);
    });
    modeButtons[mode] = btn;
    modeBar.append(btn);
  }
  controls.append(modeBar);

  const toggleLabel = element('label');
  toggleLabel.className = 'listen-toggle';
  const refToggle = element('input');
  refToggle.type = 'checkbox';
  refToggle.id = 'listen-reference-enabled';
  refToggle.checked = true;
  refToggle.setAttribute('aria-label', '调律参考总开关');
  refToggle.addEventListener('change', () => {
    engine.setReferenceEnabled(refToggle.checked);
    root.dataset.referenceEnabled = String(refToggle.checked);
    syncTransport();
    setStatus(refToggle.checked ? '调律参考已打开。' : '调律参考已关闭，只剩原声。');
  });
  toggleLabel.append(refToggle, document.createTextNode('调律参考总开关'));
  controls.append(toggleLabel);
  root.append(controls);

  const status = element('div', '当前为原声 + 参考叠放：两条声轨共享同一个播放时钟，切换内容或拖动都不会另起会漂移的时钟。');
  status.className = 'listen-status';
  status.id = 'listen-status';
  root.append(status);

  const canvasWrap = element('div');
  canvasWrap.className = 'listen-canvas-wrap';
  const canvas = element('canvas');
  canvas.id = 'listen-timeline';
  canvas.width = CANVAS_W;
  canvas.height = CANVAS_H;
  canvas.setAttribute('role', 'img');
  canvas.setAttribute('aria-label', '原声与调律参考波形、音符区间与播放头，点击或拖动可定位');
  canvasWrap.append(canvas);
  root.append(canvasWrap);

  const background = document.createElement('canvas');
  background.width = CANVAS_W;
  background.height = CANVAS_H;
  const bg = background.getContext('2d');
  const ctx2d = canvas.getContext('2d');

  const exportRow = element('div');
  exportRow.className = 'listen-export';
  const exportBtn = element('button', '下载当前混听校样 (WAV)');
  exportBtn.type = 'button';
  exportBtn.id = 'listen-export';
  exportBtn.setAttribute('aria-label', '导出当前原声与参考叠放的混听 WAV');
  exportBtn.addEventListener('click', () => {
    const channels = engine.mixedSamples();
    download('pitch-rail-mix.wav', encodeWavPCM16(channels, pcm.rate), 'audio/wav');
    setStatus(`已导出当前混听校样：${MODE_LABELS[engine.mode]}，长度 ${pcm.duration.toFixed(2)} s，采样率 ${pcm.rate} Hz。`);
  });
  const exportHint = element('span', '导出与试听使用同一段参考样点。');
  exportHint.className = 'listen-hint';
  exportRow.append(exportBtn, exportHint);
  root.append(exportRow);

  function setStatus(text) {
    status.textContent = text;
  }

  function syncMode() {
    for (const [mode, btn] of Object.entries(modeButtons)) btn.setAttribute('aria-pressed', mode === engine.mode ? 'true' : 'false');
    root.dataset.mode = engine.mode;
  }

  function syncTransport() {
    const position = engine.positionNow;
    root.dataset.playing = String(engine.playing);
    root.dataset.position = position.toFixed(3);
    playBtn.textContent = engine.playing ? '⏸ 暂停' : '▶ 播放';
    timeLabel.textContent = `${position.toFixed(2)} / ${pcm.duration.toFixed(2)} s`;
    if (!dragging) seek.value = String(position);
    drawPlayhead(position);
  }

  engine.onState = syncTransport;

  function drawBackground() {
    bg.clearRect(0, 0, CANVAS_W, CANVAS_H);
    bg.fillStyle = '#10191d';
    bg.fillRect(0, 0, CANVAS_W, CANVAS_H);
    bg.font = '12px system-ui';
    bg.fillStyle = '#9fb4bb';
    bg.fillText('原声', 8, ORIG_TOP + 12);
    bg.fillText('参考', 8, REF_TOP + 12);
    paintPeaks(bg, originalPeaks, ORIG_TOP, ORIG_H, '#5d8492');
    paintPeaks(bg, referencePeaks, REF_TOP, REF_H, '#3f6c74');

    segments.forEach((seg, i) => {
      const x0 = xForTime(seg.start, pcm.duration);
      const x1 = xForTime(seg.end, pcm.duration);
      bg.fillStyle = engine.enabled && flags[i] ? 'rgba(155,217,238,.20)' : 'rgba(255,255,255,.04)';
      bg.fillRect(x0, REF_TOP, Math.max(1, x1 - x0), REF_H);
      bg.fillStyle = engine.enabled && flags[i] ? '#c7dce5' : '#63737a';
      bg.fillText(seg.label, x0 + 3, REF_TOP - 5);
      bg.fillStyle = '#8fa3a9';
      bg.fillText(`${seg.hz.toFixed(1)} Hz`, Math.min(x1 + 4, CANVAS_W - PAD_R - 52), REF_TOP - 5);
    });

    bg.fillStyle = '#c7dce5';
    bg.fillText('0 s', PAD_L, AXIS_Y);
    bg.fillText(`${pcm.duration.toFixed(2)} s`, CANVAS_W - PAD_R - 40, AXIS_Y);
  }

  function drawPlayhead(position) {
    ctx2d.drawImage(background, 0, 0);
    const x = xForTime(position, pcm.duration);
    ctx2d.strokeStyle = '#9bd9ee';
    ctx2d.lineWidth = 2;
    ctx2d.beginPath();
    ctx2d.moveTo(x, 12);
    ctx2d.lineTo(x, REF_TOP + REF_H + 4);
    ctx2d.stroke();
    ctx2d.lineWidth = 1;
  }

  function timeFromEvent(event) {
    const rect = canvas.getBoundingClientRect();
    const x = ((event.clientX - rect.left) / Math.max(1, rect.width)) * CANVAS_W;
    const span = CANVAS_W - PAD_L - PAD_R;
    return clampSeconds(((x - PAD_L) / span) * pcm.duration, pcm.duration);
  }

  function seekTo(t) {
    engine.seek(t);
    syncTransport();
    if (engine.playing) ensureAnimation();
  }

  canvas.addEventListener('pointerdown', event => {
    canvas.setPointerCapture?.(event.pointerId);
    dragging = true;
    resumeAfterDrag = engine.playing;
    if (engine.playing) engine.pause();
    seekTo(timeFromEvent(event));
  });
  canvas.addEventListener('pointermove', event => {
    if (!dragging) return;
    seekTo(timeFromEvent(event));
  });
  const endDrag = () => {
    if (!dragging) return;
    dragging = false;
    if (resumeAfterDrag) {
      engine.play();
      ensureAnimation();
    }
    syncTransport();
  };
  canvas.addEventListener('pointerup', endDrag);
  canvas.addEventListener('pointercancel', endDrag);

  seek.addEventListener('pointerdown', () => {
    dragging = true;
    resumeAfterDrag = engine.playing;
    if (engine.playing) engine.pause();
  });
  seek.addEventListener('input', () => {
    engine.seek(Number(seek.value));
    syncTransport();
  });
  seek.addEventListener('change', () => {
    dragging = false;
    if (resumeAfterDrag) {
      engine.play();
      ensureAnimation();
    }
    syncTransport();
  });

  playBtn.addEventListener('click', () => {
    engine.toggle();
    syncTransport();
    if (engine.playing) ensureAnimation();
  });

  let frameRequest = 0;
  function ensureAnimation() {
    if (frameRequest) return;
    const tick = () => {
      engine.finishIfDone();
      syncTransport();
      frameRequest = engine.playing ? requestAnimationFrame(tick) : 0;
    };
    frameRequest = requestAnimationFrame(tick);
  }

  const api = {
    element: root,
    engine,
    wav: wavBase64,
    selectNote(index, middle = false) {
      const seg = segments[index];
      if (!seg) return;
      const at = middle ? seg.start + (seg.end - seg.start) / 2 : seg.start;
      const wasPlaying = engine.playing;
      engine.seek(at);
      if (!wasPlaying) engine.play();
      syncTransport();
      ensureAnimation();
      setStatus(`从音符 ${seg.label} 的${middle ? '中间' : '起点'}（${at.toFixed(2)} s）连续播放：${MODE_LABELS[engine.mode]}。`);
    },
    setNoteEnabled(index, on) {
      engine.setNoteEnabled(index, on);
      const box = root.querySelector(`#ref-note-${index}`);
      if (box) box.checked = !!on;
      drawBackground();
      syncTransport();
    },
    noteEnabled(index) {
      return !!engine.flags[index];
    },
    setMode(mode) {
      engine.setMode(mode);
      syncMode();
      drawBackground();
      syncTransport();
    },
    setReferenceEnabled(on) {
      refToggle.checked = !!on;
      engine.setReferenceEnabled(on);
      root.dataset.referenceEnabled = String(engine.enabled);
      drawBackground();
      syncTransport();
    },
    seek(t) {
      seekTo(t);
    },
    play() {
      engine.play();
      syncTransport();
      ensureAnimation();
    },
    pause() {
      engine.pause();
      syncTransport();
    },
    state() {
      return {
        position: engine.playing ? engine.positionNow : engine.position,
        playing: engine.playing,
        mode: engine.mode,
        enabled: engine.enabled,
        flags: flags.slice()
      };
    },
    restore(state) {
      if (!state) return;
      if (state.mode) this.setMode(state.mode);
      if (state.flags) {
        segments.forEach((_, i) => {
          const on = state.flags[i] === undefined ? true : !!state.flags[i];
          engine.setNoteEnabled(i, on);
        });
      }
      if (state.enabled !== undefined) this.setReferenceEnabled(state.enabled);
      if (Number.isFinite(state.position)) this.seek(state.position);
      drawBackground();
      syncTransport();
      // An A4 change re-renders the reference; if the listener was playing,
      // resume at the same recording position so the new target is heard from
      // the very same spot rather than silently pausing.
      if (state.playing) {
        engine.play();
        syncTransport();
        ensureAnimation();
      }
    },
    mixedSamples() {
      return engine.mixedSamples();
    },
    dispose() {
      engine.playing = false;
      engine.stopSources();
      if (engine.ctx) {
        engine.ctx.close?.().catch(() => {});
        engine.ctx = null;
      }
      if (frameRequest) {
        cancelAnimationFrame(frameRequest);
        frameRequest = 0;
      }
    },
    referenceSpan(index) {
      return engine.referenceSpan(index);
    }
  };

  // Expose the API on the element so a re-run with a new A4 can carry the
  // listening position, mode and per-note switches onto the fresh reference.
  root.__listen = api;

  let available = true;
  try {
    const Ctor = window.AudioContext || window.webkitAudioContext;
    if (!Ctor) throw new Error('当前浏览器不支持 Web Audio');
  } catch (error) {
    available = false;
    setStatus(`此浏览器无法使用 Web Audio，已退回完整录音播放：${error.message}`);
  }
  if (!available) {
    const audio = element('audio');
    audio.controls = true;
    audio.src = `data:audio/wav;base64,${wavBase64}`;
    root.append(audio);
    const refAudio = element('audio');
    refAudio.controls = true;
    refAudio.src = `data:audio/wav;base64,${data.referenceWav}`;
    root.append(element('p', '参考声轨（单独试听）：'), refAudio);
  }

  drawBackground();
  drawPlayhead(0);

  return api;
}
