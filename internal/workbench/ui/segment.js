// 按给定区间两端播放原录音：从 start 起跳，到达 end 立即暂停。
// 用 requestAnimationFrame 逐帧检查 currentTime（timeupdate 粒度约 100–250 ms，
// 对 24 ms 的短 A4 区间太粗），保证“按给出的区间两端播放”。

let active = null;

export function playRange(audio, start, end, options = {}) {
  stopRange();
  const controller = createController(audio, start, end, options);
  active = controller;
  controller.start();
  return controller;
}

export function stopRange() {
  if (active) {
    active.cancel();
    active = null;
  }
}

function createController(audio, start, end, options) {
  let raf = 0;
  let cancelled = false;
  let finished = false;

  const finish = reason => {
    if (finished || cancelled) return;
    finished = true;
    cancelAnimationFrame(raf);
    if (!audio.paused) audio.pause();
    if (active === controller) active = null;
    options.onEnd?.(reason);
  };

  const tick = () => {
    if (cancelled) return;
    if (audio.ended || audio.currentTime >= end - 0.003) {
      finish('end');
      return;
    }
    raf = requestAnimationFrame(tick);
  };

  const controller = {
    start() {
      const duration = Number.isFinite(audio.duration) ? audio.duration : end;
      audio.currentTime = Math.max(0, Math.min(start, duration || start));
      const playing = audio.play();
      if (playing && typeof playing.catch === 'function') {
        playing.catch(() => finish('error'));
      }
      raf = requestAnimationFrame(tick);
      options.onStart?.();
    },
    cancel() {
      cancelled = true;
      cancelAnimationFrame(raf);
      options.onCancel?.();
    }
  };
  return controller;
}
