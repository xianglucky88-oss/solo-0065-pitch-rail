import { element } from './dom.js';
import { table } from './table.js';
import { fileLink } from './download.js';
import { trace } from './trace.js';
import { player } from './player.js';
import { createEvidencePanel } from './evidence.js';
import { notesTable } from './notes.js';

export function present(target, data, input) {
  target.replaceChildren(element('h2', '音高轨迹'), trace(data.frames));

  let evidence = null;
  try {
    evidence = createEvidencePanel(input.wav, data);
    target.append(evidence.element);
  } catch (error) {
    console.error('evidence panel unavailable', error);
    target.append(element('p', '逐路证据播放器初始化失败，改用完整 WAV 播放器：' + error.message));
    target.append(player(input.wav));
  }

  if (!evidence) {
    // Minimal fallback that still jumps each note to its marked position in
    // the original recording.
    const audio = player(input.wav);
    target.append(audio);
    evidence = {
      selectNote(index) {
        const note = data.notes?.[index];
        if (note) {
          audio.currentTime = note.start;
          audio.play().catch(() => {});
        }
      }
    };
  }

  target.append(notesTable(data.notes, evidence));
  target.append(fileLink('pitch.csv', data.csv, 'text/csv', '下载逐帧 CSV'));

  const inspect = element('details');
  inspect.append(element('summary', '查看前 100 帧数据'));
  inspect.append(table(['时间', '频率', '可信度', '音分', '话筒', '标记'], data.frames.slice(0, 100).map(f => [
    f.time.toFixed(3),
    f.hz?.toFixed(2),
    f.confidence.toFixed(2),
    f.cents?.toFixed(1),
    f.channel || '—',
    f.flag || (f.review ? 'review' : '—')
  ])));
  target.append(inspect);
}
