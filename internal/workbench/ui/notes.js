import { element } from './dom.js';
import { table } from './table.js';

// 原始初始估计的连续音符表：点击音名按钮按“估计区间”实际范围试听。
export function notes(data, range) {
  const box = element('div');
  box.append(element('h3', '初始估计 · 连续音符'));
  box.append(element('p', '这是同一份原始逐帧估计生成的区间；点击音名只试听该估计范围，可与下方核准区间对照。'));
  if (!data.length) {
    box.append(element('p', '未检测到稳定音符'));
    return box;
  }
  const summary = table(['音符', '区间 (s)', '平均音分', '音分标准差', '试听估计范围'],
    data.map(n => [n.label, `${n.start.toFixed(2)}–${n.end.toFixed(2)}`, n.bias.toFixed(1), n.spread.toFixed(1), '']));
  const rows = Array.from(summary.querySelectorAll('tbody tr'));
  rows.forEach((row, i) => {
    const n = data[i];
    const jump = element('button', n.label);
    jump.type = 'button';
    jump.title = `试听估计区间 ${n.start.toFixed(2)}–${n.end.toFixed(2)}s`;
    jump.addEventListener('click', event => range.playRange(n.start, n.end, event.currentTarget));
    row.cells[0].replaceChildren(jump);
    const play = element('button', '试听');
    play.type = 'button';
    play.className = 'play-range';
    play.addEventListener('click', event => range.playRange(n.start, n.end, event.currentTarget));
    row.cells[4].replaceChildren(play);
  });
  box.append(summary);
  return box;
}
