import { element } from './dom.js';
import { table } from './table.js';

const describe = cut => (cut.applied ? '已分段' : '仅核听');

export function cuts(data, audio) {
  const box = element('div');
  box.append(element('h3', '重新起音核听点'));
  if (!data.length) {
    box.append(element('p', '未发现同一音高内部的重新起音'));
    return box;
  }
  const summary = table(
    ['时间 (s)', '回落 (dB)', '回升 (ms)', '处理'],
    data.map(cut => [cut.time.toFixed(3), cut.depthDb.toFixed(1), cut.attackMs.toFixed(0), describe(cut)])
  );
  for (const [i, row] of Array.from(summary.querySelectorAll('tbody tr')).entries()) {
    const jump = element('button', '试听');
    jump.addEventListener('click', () => {
      audio.currentTime = Math.max(0, data[i].time - 0.15);
      audio.play().catch(() => {});
    });
    row.cells[0].append(' ', jump);
  }
  box.append(summary);
  if (data.some(cut => !cut.applied)) {
    box.append(element('p', '“仅核听”的位置有响度回落，但不足以可靠分段；请从该点前后试听确认。'));
  }
  return box;
}
