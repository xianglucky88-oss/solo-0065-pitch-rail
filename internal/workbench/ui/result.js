import { element } from './dom.js';
import { table } from './table.js';
import { fileLink } from './download.js';
import { trace } from './trace.js';
import { player } from './player.js';
import { createReferencePanel } from './reference.js';
import { notesTable } from './notes.js';

export function present(target, data, input) {
  const oldListen = target.querySelector('#listen')?.__listen;
  const previous = oldListen?.state?.();
  oldListen?.dispose?.();
  target.replaceChildren(element('h2', '音高轨迹'), trace(data.frames));

  let listen = null;
  try {
    listen = createReferencePanel(input.wav, data);
    target.append(listen.element);
    if (previous) listen.restore(previous);
  } catch (error) {
    console.error('reference panel unavailable', error);
    target.append(element('p', '调律参考试听初始化失败，改用完整 WAV 播放器：' + error.message));
    target.append(player(input.wav));
  }

  target.append(notesTable(data.notes, listen));
  target.append(fileLink('pitch.csv', data.csv, 'text/csv', '下载逐帧 CSV'));

  const inspect = element('details');
  inspect.append(element('summary', '查看前 100 帧数据'));
  inspect.append(table(['时间', '频率', '可信度', '音分'], data.frames.slice(0, 100).map(f => [f.time.toFixed(3), f.hz?.toFixed(2), f.confidence.toFixed(2), f.cents?.toFixed(1)])));
  target.append(inspect);
}
