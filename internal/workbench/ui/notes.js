import { element } from './dom.js';
import { table } from './table.js';
import { playRange } from './player.js';
import { evidence } from './evidence.js';

export function notes(data, audio) {
  const box = element('div');
  box.append(element('h3', '连续音符'));
  const list = Array.isArray(data?.notes) ? data.notes : [];
  if (!list.length) {
    box.append(element('p', '未检测到稳定音符'));
  } else {
    const summary = table(
      ['音符', '区间 (s)', '平均音分', '音分标准差', '可信度'],
      list.map(n => [
        n.label,
        `${n.start.toFixed(3)}–${n.end.toFixed(3)}`,
        n.bias?.toFixed(1) ?? '—',
        n.spread?.toFixed(1) ?? '—',
        n.confidence ? n.confidence.toFixed(2) : '—'
      ])
    );
    const rows = Array.from(summary.querySelectorAll('tbody tr'));
    for (const [i, row] of rows.entries()) {
      const n = list[i];
      // 按钮文字保持音符名本身，便于按音符名点击；完整说明放在 aria/title。
      const jump = element('button', n.label);
      jump.type = 'button';
      jump.className = 'note-play';
      jump.setAttribute('aria-label', `只试听 ${n.label} 自己对应的原声区间 ${n.start.toFixed(3)}–${n.end.toFixed(3)} 秒，到区间结束停止`);
      jump.title = `点击只播放 ${n.label} 的原声区间（${n.start.toFixed(3)}–${n.end.toFixed(3)} s），播完即停`;
      jump.addEventListener('click', () => {
        playRange(audio, n.start, n.end);
        summary.querySelectorAll('.note-play').forEach(b => b.classList.remove('active'));
        jump.classList.add('active');
      });
      row.cells[0].replaceChildren(jump);
    }
    box.append(summary);
    const hint = element('p', '点击音符名：只播放该音符自己对应的原声区间，播放到区间终点即停；下方播放器可听整段录音。');
    hint.className = 'hint';
    box.append(hint);
  }
  box.append(evidence(data?.regions ?? [], audio));
  return box;
}
