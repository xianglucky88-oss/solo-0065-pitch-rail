import { element } from './dom.js';
export function player(wav) {
  const audio = element('audio');
  audio.controls = true;
  audio.preload = 'metadata';
  audio.src = `data:audio/wav;base64,${wav}`;
  return audio;
}
