import { element } from './dom.js';
import { table } from './table.js';
import { fileLink } from './download.js';
import { trace } from './trace.js';
import { player } from './player.js';
import { notes } from './notes.js';
import { createRangePlayer } from './range.js';
import { mountReview } from './review.js';

export function present(target, data, input, hooks = {}) {
  const audio = player(input.wav);
  const range = createRangePlayer(audio);
  const report = hooks.report || (() => {});
  target.replaceChildren(
    element('h2', '音高轨迹'),
    trace(data.frames),
    audio,
    notes(data.notes, range),
    fileLink('pitch.csv', data.csv, 'text/csv', '下载逐帧 CSV（原始估计回查）')
  );

  const reviewHost = element('div');
  reviewHost.className = 'review-host';
  mountReview(reviewHost, { input, result: data, report, range, audio });
  target.append(reviewHost);

  const inspect = element('details');
  inspect.append(element('summary', '查看前 100 帧原始逐帧数据'));
  inspect.append(table(['时间', '频率', '可信度', '音分'], data.frames.slice(0, 100).map(f => [f.time.toFixed(3), f.hz?.toFixed(2), f.confidence.toFixed(2), f.cents?.toFixed(1)])));
  target.append(inspect);
}
