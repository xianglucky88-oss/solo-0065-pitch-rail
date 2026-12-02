import { element } from './dom.js';
import { playRange } from './player.js';

// evidence 渲染“证据不足”的候选段：截短的 50 ms 低音不会被误判成 C1，
// 但仍提供可点听的可能起点范围（播放该段对应的原声区间）。
export function evidence(regions, audio) {
  const box = element('div');
  const insufficient = (regions || []).filter(r => r.status === 'insufficient');
  if (!insufficient.length) return box;

  const heading = element('h3', '证据不足的候选段');
  box.append(heading);
  const intro = element('p', '以下片段长度不足以支撑从最低频率起的稳定音高判定，因此不给出音符；可点听对应的原声起点范围。');
  intro.className = 'hint';
  box.append(intro);

  for (const region of insufficient) {
    const card = element('div');
    card.className = 'evidence-card';
    const title = element('p', `候选低音段 · ${region.start.toFixed(3)}–${region.end.toFixed(3)} s（实测证据 ${region.evidenceMs.toFixed(0)} ms）`);
    title.className = 'evidence-title';
    card.append(title);
    card.append(element('p', region.reason || '该片段证据不足以确认音高。'));

    const ranges = region.candidateRanges && region.candidateRanges.length
      ? region.candidateRanges
      : [{ start: region.start, end: region.end, label: '试听可能的起点范围' }];
    for (const range of ranges) {
      const button = element('button', range.label || '试听可能的起点范围');
      button.type = 'button';
      button.className = 'range-play';
      button.setAttribute('aria-label', `试听可能的起点范围 ${range.start.toFixed(3)} 至 ${range.end.toFixed(3)} 秒`);
      button.title = `只播放 ${range.start.toFixed(3)}–${range.end.toFixed(3)} 秒的原声`;
      button.addEventListener('click', () => {
        playRange(audio, range.start, range.end);
        for (const other of box.querySelectorAll('.range-play')) other.classList.remove('active');
        button.classList.add('active');
      });
      card.append(button);
    }
    box.append(card);
  }
  return box;
}
