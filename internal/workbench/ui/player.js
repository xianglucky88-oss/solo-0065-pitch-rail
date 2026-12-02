import { element } from './dom.js';

let currentAudio = null;
let activeRange = null;

export function player(wav) {
  // 重新渲染结果时，停掉上一个播放器及其区间看门狗，避免旧录音继续响。
  if (currentAudio && currentAudio !== document.activeElement) {
    try {
      currentAudio.pause();
    } catch {
      /* 已脱离文档的元素忽略 */
    }
  }
  cancelRange();
  const audio = element('audio');
  audio.controls = true;
  audio.preload = 'metadata';
  audio.src = `data:audio/wav;base64,${wav}`;
  audio.dataset.rangeActive = '0';
  currentAudio = audio;
  return audio;
}

function cancelRange() {
  if (!activeRange) return;
  clearInterval(activeRange.timer);
  clearTimeout(activeRange.hardTimer);
  activeRange.audio.removeEventListener('pause', activeRange.onPause);
  activeRange.audio.dataset.rangeActive = '0';
  activeRange = null;
}

/**
 * 只播放 audio 所对应录音的 [start, end) 原声区间，到 end 立即暂停并把
 * 播放头停在区间终点。轮询间隔 8 ms，足以保证 24 ms 的短高音也不会
 * 被长窗口式播放拖散；点击另一个区间会无缝改播新区间。
 */
export function playRange(audio, start, end) {
  cancelRange();
  const duration = Number.isFinite(audio.duration) && audio.duration > 0 ? audio.duration : Infinity;
  const s = Math.max(0, start);
  const e = Math.max(s + 0.005, Math.min(end, duration));

  const state = { audio, timer: 0, hardTimer: 0, finished: false, onPause: null };
  audio.dataset.rangeStart = s.toFixed(3);
  audio.dataset.rangeEnd = e.toFixed(3);
  audio.dataset.rangeActive = '1';

  const finish = () => {
    if (state.finished) return;
    state.finished = true;
    clearInterval(state.timer);
    clearTimeout(state.hardTimer);
    audio.removeEventListener('pause', state.onPause);
    audio.dataset.rangeActive = '0';
    try {
      audio.pause();
    } catch {
      /* ignore */
    }
    try {
      audio.currentTime = e;
    } catch {
      /* ignore */
    }
    if (activeRange === state) activeRange = null;
    audio.dispatchEvent(new CustomEvent('rangeend', { detail: { start: s, end: e } }));
  };

  // 用户按原生控件暂停/拖动时，取消区间看门狗，避免与手动播放打架。
  state.onPause = () => {
    if (!state.finished) cancelRange();
  };
  audio.addEventListener('pause', state.onPause);

  state.timer = setInterval(() => {
    if (state.finished) {
      clearInterval(state.timer);
      return;
    }
    if (audio.currentTime >= e) finish();
  }, 8);
  // 墙钟兜底：即使媒体时钟在特殊环境下不前进，也保证到点停止。
  state.hardTimer = setTimeout(finish, Math.max(40, (e - s) * 1000) + 250);

  activeRange = state;
  try {
    audio.currentTime = s;
  } catch {
    /* metadata 未就绪时 play 会顺带定位 */
  }
  const promise = audio.play();
  if (promise && typeof promise.catch === 'function') {
    promise.catch(() => cancelRange());
  }
  return finish;
}
