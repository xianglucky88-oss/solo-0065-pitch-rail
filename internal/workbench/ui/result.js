import { element } from './dom.js';
import { table } from './table.js';
import { fileLink } from './download.js';
import { trace } from './trace.js';
import { player } from './player.js';
import { notes } from './notes.js';
export function present(target, data, input) {
  const audio = player(input.wav);
  target.replaceChildren(
    element('h2', '音高轨迹'),
    trace(data.frames, data.duration),
    audio,
    notes(data, audio),
    fileLink('pitch.csv', data.csv, 'text/csv', '下载逐帧 CSV')
  );
  const inspect = element('details');
  inspect.append(element('summary', '查看前 100 帧数据'));
  inspect.append(table(['时间', '频率', '可信度', '音分', '状态'], data.frames.slice(0, 100).map(f => [
    f.time.toFixed(3),
    f.hz?.toFixed(2),
    f.confidence.toFixed(2),
    f.cents?.toFixed(1),
    f.status === 'insufficient' ? '证据不足' : f.status === 'silence' ? '静音' : '有声'
  ])));
  target.append(inspect);
}
