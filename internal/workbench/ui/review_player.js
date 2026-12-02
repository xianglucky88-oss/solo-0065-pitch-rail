import { nextPlayback } from './play_plan.js';
import { decodeBase64Bytes, decodeInterleavedPCM16 } from './pcm_codec.js';

// ReviewPlayer 在浏览器里实现与 Go ContinuousSession 相同的断点语义：
// 连续复听从最早所选窗起点开始，按服务端计划的 runs 调度原声；遇到
// 最早缺样位置即停在该帧之前；补件后由 UI 调用 resume()，游标仍停在
// 断点，继续的第一帧就是刚恢复的源样本。单独点听走独立音源，不触碰
// 连续复听游标。
export class ReviewPlayer {
  constructor({ onPosition, onState } = {}) {
    this.onPosition = onPosition ?? (() => {});
    this.onState = onState ?? (() => {});
    this.audioCtx = null;
    this.handover = null;
    this.review = null;
    this.segments = []; // 解码后的连续段 {start,end,rate,channels,data:Float32Array[]}
    this.cursor = 0;
    this.phase = 'idle'; // idle | playing | stopped | finished
    this.stopAt = null;
    this.token = 0; // 连续轮次令牌：stop/新一轮使旧回调失效
    this.source = null;
    this.positionRaf = 0;
    this.timing = null;
    this.auditionSource = null;
    this.auditionToken = 0;
  }

  ensureContext() {
    if (!this.audioCtx) {
      const Ctx = globalThis.AudioContext || globalThis.webkitAudioContext;
      this.audioCtx = new Ctx();
    }
    if (this.audioCtx.state === 'suspended') void this.audioCtx.resume();
    return this.audioCtx;
  }

  setBundle(handover, review, { fresh = false } = {}) {
    this.handover = handover;
    this.review = review;
    this.decodeSegments();
    if (fresh || this.phase === 'idle' || this.phase === 'finished') {
      this.resetCursor();
    } else if (review?.plan && this.cursor > review.plan.latestEnd) {
      this.resetCursor();
    }
    // 补件只更新证据状态：不自动播放，相位回到 stopped（若此前停在断点）。
    if (!fresh && this.phase === 'stopped') {
      this.stopAt = review.plan?.breakpoint ?? this.stopAt;
    }
  }

  resetCursor() {
    this.cancelContinuous();
    this.cursor = this.review?.plan?.earliestStart ?? 0;
    this.phase = 'idle';
    this.stopAt = null;
    this.emitState();
    this.emitPosition(this.cursor);
  }

  decodeSegments() {
    const channels = this.handover?.source?.channels ?? 2;
    const rate = this.handover?.source?.rate ?? 44100;
    this.segments = (this.handover?.segments ?? [])
      .map(segment => {
        const bytes = decodeBase64Bytes(segment.pcm);
        const { frameCount, channelsData } = decodeInterleavedPCM16(bytes, channels);
        return { start: segment.start, end: segment.start + frameCount, rate, channels, data: channelsData };
      })
      .sort((a, b) => a.start - b.start);
  }

  findSegment(position) {
    return this.segments.find(seg => position >= seg.start && position < seg.end) ?? null;
  }

  // 从稀疏段中拷贝 [from,to) 的各声道样本到一个 AudioBuffer。
  buildRangeBuffer(from, to) {
    const ctx = this.ensureContext();
    const channels = this.handover.source.channels;
    const rate = this.handover.source.rate;
    const frames = to - from;
    const buffer = ctx.createBuffer(channels, frames, rate);
    const output = Array.from({ length: channels }, (_, ch) => buffer.getChannelData(ch));
    let pos = from;
    while (pos < to) {
      const seg = this.findSegment(pos);
      if (!seg) throw new Error(`缺少源样本帧 ${pos}，无法构建播放缓冲`);
      const copyEnd = Math.min(to, seg.end);
      const offset = pos - seg.start;
      const count = copyEnd - pos;
      for (let ch = 0; ch < channels; ch++) {
        output[ch].set(seg.data[ch].subarray(offset, offset + count), pos - from);
      }
      pos = copyEnd;
    }
    return buffer;
  }

  emitState() {
    this.onState({ phase: this.phase, cursor: this.cursor, stopAt: this.stopAt, review: this.review });
  }

  emitPosition(position) {
    this.onPosition({ position, rate: this.handover?.source?.rate ?? 0 });
  }

  startPositionTicker(token) {
    cancelAnimationFrame(this.positionRaf);
    const tick = () => {
      if (token !== this.token || !this.timing) return;
      const { startCtx, from, rate, to } = this.timing;
      const elapsed = this.audioCtx.currentTime - startCtx;
      const position = Math.min(to, Math.max(from, from + elapsed * rate));
      this.emitPosition(position);
      this.positionRaf = requestAnimationFrame(tick);
    };
    this.positionRaf = requestAnimationFrame(tick);
  }

  stopPositionTicker() {
    cancelAnimationFrame(this.positionRaf);
    this.positionRaf = 0;
    this.timing = null;
  }

  cancelContinuous() {
    this.token++;
    this.stopPositionTicker();
    if (this.source) {
      this.source.onended = null;
      try { this.source.stop(); } catch { /* 已停止 */ }
      this.source = null;
    }
  }

  // 从头开始一轮：游标回到最早所选窗起点。
  startRound() {
    if (!this.review) return;
    this.cancelAudition();
    this.cancelContinuous();
    this.cursor = this.review.plan.earliestStart;
    this.stopAt = null;
    this.phase = 'playing';
    this.emitState();
    void this.pump(this.token);
  }

  // 接手人点“继续”：使用当前游标（断点）与最新计划推进。
  resume() {
    if (!this.review) return;
    if (this.phase === 'finished') {
      this.startRound();
      return;
    }
    this.cancelContinuous();
    const token = this.token;
    this.phase = 'playing';
    this.emitState();
    void this.pump(token);
  }

  stop() {
    this.cancelContinuous();
    this.phase = 'stopped';
    this.stopAt = this.review?.plan?.breakpoint ?? this.cursor;
    this.emitState();
  }

  async pump(token) {
    if (token !== this.token || !this.review) return;
    const step = nextPlayback(this.review.plan, this.cursor);
    this.cursor = step.cursor;

    if (step.finished) {
      this.phase = 'finished';
      this.stopAt = null;
      this.stopPositionTicker();
      this.emitPosition(this.review.plan.latestEnd);
      this.emitState();
      return;
    }
    if (step.stopped && !step.play) {
      // 断点仍缺证：立即停在同一位置，不播放任何声音。
      this.phase = 'stopped';
      this.stopAt = step.stopAt;
      this.stopPositionTicker();
      this.emitPosition(step.stopAt ?? this.cursor);
      this.emitState();
      return;
    }

    const { start, end } = step.play;
    let buffer;
    try {
      buffer = this.buildRangeBuffer(start, end);
    } catch (error) {
      this.phase = 'stopped';
      this.stopAt = start;
      this.emitState();
      return;
    }
    const ctx = this.ensureContext();
    await ctx.resume().catch(() => {});
    if (token !== this.token) return;
    const source = ctx.createBufferSource();
    source.buffer = buffer;
    source.connect(ctx.destination);
    this.source = source;
    const startCtx = ctx.currentTime + 0.03;
    this.timing = { startCtx, from: start, rate: this.handover.source.rate, to: end };
    this.startPositionTicker(token);
    source.onended = () => {
      if (token !== this.token) return;
      this.source = null;
      this.stopPositionTicker();
      this.emitPosition(end);
      if (step.stopped) {
        // 本段是断点前最后一段：听完 end-1 帧（即断点前一帧）后停住。
        this.phase = 'stopped';
        this.stopAt = step.stopAt;
        this.cursor = step.cursor;
        this.emitState();
        return;
      }
      void this.pump(token);
    };
    source.start(startCtx);
  }

  // 单独点听某个证据完好的窗：只播放该窗原区间，到末尾即停；
  // 完全不修改连续复听游标/相位。
  auditionWindow(windowReview) {
    return new Promise((resolve, reject) => {
      if (!windowReview || windowReview.status !== 'ready') {
        reject(new Error('该窗证据不完整，不能单独点听'));
        return;
      }
      this.cancelAudition();
      const token = ++this.auditionToken;
      let buffer;
      try {
        buffer = this.buildRangeBuffer(windowReview.start, windowReview.end);
      } catch (error) {
        reject(error);
        return;
      }
      const ctx = this.ensureContext();
      void ctx.resume().catch(() => {});
      const source = ctx.createBufferSource();
      source.buffer = buffer;
      source.connect(ctx.destination);
      this.auditionSource = source;
      source.onended = () => {
        if (token !== this.auditionToken) return;
        this.auditionSource = null;
        resolve();
      };
      source.start();
    });
  }

  cancelAudition() {
    this.auditionToken++;
    if (this.auditionSource) {
      this.auditionSource.onended = null;
      try { this.auditionSource.stop(); } catch { /* 已停止 */ }
      this.auditionSource = null;
    }
  }
}
