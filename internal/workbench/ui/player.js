import { element } from './dom.js';
export function player(wav, nominalHz) {
  const audio = element('audio');
  audio.controls = true;
  audio.preload = 'metadata';
  audio.src = `data:audio/wav;base64,${wav}`;
  // 试听始终按原 WAV 的标称时间轴定位：把源样点换算成标称秒，
  // 浏览器再从该样点开始解码播放，不经过校正后的时间网格。
  audio.seekToSample = sample => {
    audio.currentTime = Math.max(0, sample / nominalHz);
  };
  return audio;
}
