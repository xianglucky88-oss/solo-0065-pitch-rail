import { element } from './dom.js';

// notesTable renders the consecutive-note table and the per-note tuning
// reference switches. Each note can be auditioned from its middle point and
// played on through to the next note using the shared listen transport.
export function notesTable(notes, listen) {
  const box = element('div');
  box.className = 'notes-panel';
  box.append(element('h3', '连续音符'));
  if (!notes || !notes.length) {
    box.append(element('p', '未检测到稳定音符：原录音没有可信定音证据的区间，参考声保持无声。'));
    return box;
  }

  const wrap = element('div');
  wrap.className = 'scroll';
  const table = element('table');
  const header = table.createTHead().insertRow();
  for (const label of ['音符', '区间 (s)', '目标音高 (Hz)', '平均音分', '音分标准差', '参考开关', '从中间点播']) {
    const th = element('th', label);
    th.scope = 'col';
    header.append(th);
  }
  const body = table.createTBody();

  notes.forEach((note, index) => {
    const row = body.insertRow();

    const labelCell = row.insertCell();
    labelCell.textContent = note.label;
    row.insertCell().textContent = `${note.start.toFixed(2)}–${note.end.toFixed(2)}`;
    row.insertCell().textContent = Number.isFinite(note.refHz) ? note.refHz.toFixed(2) : '—';
    row.insertCell().textContent = note.bias.toFixed(1);
    row.insertCell().textContent = note.spread.toFixed(1);

    const switchCell = row.insertCell();
    const embed = element('input');
    embed.type = 'checkbox';
    embed.className = 'ref-switch';
    embed.dataset.noteIndex = String(index);
    embed.id = `ref-note-${index}`;
    embed.checked = listen?.noteEnabled(index) ?? true;
    embed.setAttribute('aria-label', `音符 ${note.label} 的调律参考开关`);
    embed.addEventListener('change', () => listen?.setNoteEnabled(index, embed.checked));
    switchCell.append(embed);

    const playCell = row.insertCell();
    const play = element('button', '▶ 中间点');
    play.type = 'button';
    play.className = 'ev-note-btn';
    play.dataset.noteIndex = String(index);
    play.setAttribute('aria-label', `从 ${note.label} 中间点连续播放到下一音`);
    play.addEventListener('click', () => listen?.selectNote(index, true));
    playCell.append(play);
  });

  wrap.append(table);
  box.append(wrap);
  return box;
}
