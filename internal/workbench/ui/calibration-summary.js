import { element } from './dom.js';
import { table } from './table.js';

// 展示本次分析使用的时间轴口径与各校正段的有效采样率，
// 并把三处标记的实测时间与时间轴核对结果列出来。
export function calibrationSummary(data) {
  const box = element('div');
  box.className = 'calibration-summary';
  if (!data.calibrated) {
    box.append(element('p', `时间轴口径：录音笔标称采样率 ${data.nominalHz} Hz（未启用校时，试听按原 WAV 样点）`));
    return box;
  }
  box.append(element('p', '时间轴口径：独立计时器实测时间（分段线性校正）'));
  const anchors = data.anchors ?? [];
  const markerRows = anchors.map(a => [String(a.sample), a.time.toFixed(3)]);
  const markerTable = table(['源样点边界', '实测时间 (s)'], markerRows);
  box.append(markerTable);
  const segmentRows = [];
  for (let i = 0; i + 1 < anchors.length; i += 1) {
    const a = anchors[i];
    const b = anchors[i + 1];
    const rate = (b.sample - a.sample) / (b.time - a.time);
    const drift = (rate / data.nominalHz - 1) * 100;
    segmentRows.push([
      `${a.sample}–${b.sample}`,
      rate.toFixed(2),
      `${drift >= 0 ? '+' : ''}${drift.toFixed(2)}%`
    ]);
  }
  box.append(element('h4', '各段有效采样率'));
  box.append(table(['源样点段', '有效采样率 (Hz)', '相对标称偏差'], segmentRows));
  return box;
}
