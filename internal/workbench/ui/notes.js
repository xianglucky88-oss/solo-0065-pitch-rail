import { element } from './dom.js';
import { table } from './table.js';
import { playRange } from './segment.js';
export function notes(data, audio) {
  const box = element('div');
  box.append(element('h3', '连续音符'));
  if (!data.length) {
    box.append(element('p', '未检测到稳定音符'));
    return box;
  }
  const summary = table(['音符', '区间 (s)', '平均音分', '音分标准差'], data.map(n => [n.label, `${n.start.toFixed(2)}–${n.end.toFixed(2)}`, n.bias.toFixed(1), n.spread.toFixed(1)]));
  for (const [i, row] of Array.from(summary.querySelectorAll('tbody tr')).entries()) {
    const jump = element('button', data[i].label);
    jump.addEventListener('click', () => {
      // 只播放该常规音符区间，到 end 即停。
      playRange(audio, data[i].start, data[i].end);
    });
    row.cells[0].replaceChildren(jump);
  }
  box.append(summary);
  return box;
}
