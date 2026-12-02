// 区间点听：在同一个原始 WAV <audio> 上播放 [start,end]，到段末立即停止。
// 试听区间与页面上的分段标记使用同一份 segment.start/end。

export function playRange(audio, start, end) {
  stopRange(audio);
  const s = Math.max(0, start);
  const e = Math.max(s + 0.02, end);
  audio.currentTime = s;
  const finish = () => {
    if (!audio.paused) audio.pause();
    cleanup();
  };
  const tick = () => {
    if (audio.ended) {
      cleanup();
      return;
    }
    // 25 ms 轮询保证 timeupdate  granularity 下仍能在段末附近停止。
    if (audio.currentTime >= e - 0.01) finish();
  };
  const onTimeUpdate = () => {
    if (audio.currentTime >= e) finish();
  };
  const cleanup = () => {
    clearInterval(timer);
    audio.removeEventListener('timeupdate', onTimeUpdate);
    audio.removeEventListener('ended', cleanup);
    audio._rangeCleanup = null;
  };
  const timer = setInterval(tick, 25);
  audio.addEventListener('timeupdate', onTimeUpdate);
  audio.addEventListener('ended', cleanup);
  audio._rangeCleanup = cleanup;
  audio.play().catch(() => {});
  return cleanup;
}

export function stopRange(audio) {
  if (audio && audio._rangeCleanup) {
    audio._rangeCleanup();
  }
}
