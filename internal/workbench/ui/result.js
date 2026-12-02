import { element } from './dom.js';
import { table } from './table.js';
import { fileLink } from './download.js';
import { trace } from './trace.js';
import { player } from './player.js';
import { notes } from './notes.js';
import { mountSlowCard } from './slow.js';
export function present(target, data, input) {
  const audio = player(input.wav);
  const slowCard = mountSlowCard({
    wav: input.wav,
    notes: data.notes,
    frames: data.frames,
    preset: hasPreset(input) ? { startFrame: input.startFrame, endFrame: input.endFrame, ratio: input.ratio } : null
  });
  target.replaceChildren(
    element('h2', '音高轨迹'),
    trace(data.frames),
    slowCard,
    audio,
    notes(data.notes, audio),
    fileLink('pitch.csv', data.csv, 'text/csv', '下载逐帧 CSV')
  );
  const inspect = element('details');
  inspect.append(element('summary', '查看前 100 帧数据'), table(['时间', '频率', '可信度', '音分'], data.frames.slice(0, 100).map(f => [f.time.toFixed(3), f.hz?.toFixed(2), f.confidence.toFixed(2), f.cents?.toFixed(1)])));
  target.append(inspect);
}

function hasPreset(input) {
  return input && Number.isFinite(input.startFrame) && Number.isFinite(input.endFrame) && Number.isFinite(input.ratio);
}
