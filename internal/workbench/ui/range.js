// 范围试听控制器：让任意 <audio> 只播放指定的核准/估计区间，到 End 自动停止，
// 并给触发按钮加 is-playing 状态。
export function createRangePlayer(audio) {
  let stopAt = null;
  let raf = 0;
  let activeButton = null;

  const clearActive = () => {
    if (activeButton) {
      activeButton.classList.remove('is-playing');
      activeButton.setAttribute('aria-pressed', 'false');
      activeButton = null;
    }
  };
  const tick = () => {
    if (stopAt != null && !audio.paused && audio.currentTime >= stopAt - 0.01) {
      stopAt = null;
      cancelAnimationFrame(raf);
      audio.pause();
      clearActive();
      return;
    }
    raf = requestAnimationFrame(tick);
  };
  audio.addEventListener('pause', () => {
    if (stopAt != null) {
      stopAt = null;
      cancelAnimationFrame(raf);
      clearActive();
    }
  });

  return {
    audio,
    playRange(start, end, button) {
      this.stop();
      stopAt = end;
      activeButton = button || null;
      if (activeButton) {
        activeButton.classList.add('is-playing');
        activeButton.setAttribute('aria-pressed', 'true');
      }
      try {
        audio.currentTime = Math.max(0, start);
      } catch {
        /* 元数据未就绪时仍尝试播放 */
      }
      audio.play().catch(() => {});
      raf = requestAnimationFrame(tick);
    },
    stop() {
      stopAt = null;
      cancelAnimationFrame(raf);
      clearActive();
      try {
        audio.pause();
      } catch {
        /* ignore */
      }
    }
  };
}
