import { element } from './dom.js';
import { table } from './table.js';
import { fileLink } from './download.js';
import { trace } from './trace.js';
import { player } from './player.js';
import { notes } from './notes.js';
import { reviewPanel } from './review.js';
export function present(target, data, input) {
  const audio = player(input.wav);
  const children = [
    element('h2', '音高轨迹'),
    trace(data.frames),
    audio
  ];
  if (data.review && (input.bendReview || (data.review.bends || []).length > 0)) {
    children.push(reviewPanel(data.review, audio, input.wav));
  }
  children.push(
    notes(data.notes, audio),
    fileLink('pitch.csv', data.csv, 'text/csv', '下载逐帧 CSV')
  );
  target.replaceChildren(...children);
  const inspect = element('details');
  inspect.append(element('summary', '查看前 100 帧数据'), table(['时间', '频率', '可信度', '音分'], data.frames.slice(0, 100).map(f => [f.time.toFixed(3), f.hz?.toFixed(2), f.confidence.toFixed(2), f.cents?.toFixed(1)])));
  target.append(inspect);
}
