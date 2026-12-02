import { element } from './dom.js';
import { table } from './table.js';
import { fileLink } from './download.js';
import { trace } from './trace.js';
import { player } from './player.js';
import { notes } from './notes.js';
import { cuts } from './cuts.js';
export function present(target, data, input) {
  const audio = player(input.wav);
  const split = cuts(data.cuts ?? [], audio);
  target.replaceChildren(element('h2', '音高轨迹'), trace(data.frames, data.notes, data.cuts ?? []), audio, notes(data.notes, audio), split, fileLink('pitch.csv', data.csv, 'text/csv', '下载逐帧 CSV'));
  const inspect = element('details');
  inspect.append(element('summary', '查看前 100 帧数据'), table(['时间', '频率', '可信度', '音分'], data.frames.slice(0, 100).map(f => [f.time.toFixed(3), f.hz?.toFixed(2), f.confidence.toFixed(2), f.cents?.toFixed(1)])));
  target.append(inspect);
}
