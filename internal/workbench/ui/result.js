import { element } from './dom.js';
import { table } from './table.js';
import { fileLink } from './download.js';
import { trace } from './trace.js';
import { player } from './player.js';
import { notes } from './notes.js';
import { calibrationSummary } from './calibration-summary.js';
export function present(target, data, input) {
  const audio = player(input.wav, data.nominalHz);
  const seek = frame => {
    audio.seekToSample(frame.sourceStart);
    audio.play().catch(() => {});
  };
  target.replaceChildren(
    element('h2', '音高轨迹'),
    calibrationSummary(data),
    trace(data.frames, data.anchors, seek),
    audio,
    notes(data.notes, audio),
    fileLink('pitch.csv', data.csv, 'text/csv', '下载逐帧 CSV')
  );
  // 逐帧表：时间列显示实际经过时间，行可点击，试听从该帧的原 WAV 样点开始。
  const inspect = element('details');
  inspect.open = true;
  inspect.append(element('summary', '查看逐帧数据（点击行从对应源样点试听）'));
  const rows = data.frames.map(f => [
    f.time.toFixed(3),
    f.hz?.toFixed(2),
    f.confidence.toFixed(2),
    f.cents?.toFixed(1),
    String(f.sourceStart)
  ]);
  const wrap = table(['实际时间 (s)', '频率 (Hz)', '可信度', '音分', '源 WAV 样点'], rows);
  for (const [i, tr] of Array.from(wrap.querySelectorAll('tbody tr')).entries()) {
    tr.style.cursor = 'pointer';
    tr.title = '点击从该帧对应的原 WAV 样点开始试听';
    tr.addEventListener('click', () => seek(data.frames[i]));
  }
  inspect.append(wrap);
  target.append(inspect);
}
