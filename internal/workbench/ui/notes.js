import { element } from './dom.js';

function channelBadge(channel) {
  const badge = element('span');
  badge.className = 'ch-badge ch-' + (channel || 'mono');
  badge.textContent = channel === 'left' ? '左话筒 L' : channel === 'right' ? '右话筒 R' : '单声道';
  return badge;
}

// notesTable renders the consecutive-note table. Each row carries its own
// evidence button bound to that note's independently computed microphone;
// clicking it never inherits the previous note's channel choice.
export function notesTable(notes, evidence) {
  const box = element('div');
  box.className = 'notes-panel';
  box.append(element('h3', '连续音符'));
  if (!notes || !notes.length) {
    box.append(element('p', '未检测到稳定音符：两路都只有噪声时不会从中强挑音高。'));
    return box;
  }

  const wrap = element('div');
  wrap.className = 'scroll';
  const table = element('table');
  const header = table.createTHead().insertRow();
  for (const label of ['音符', '区间 (s)', '支撑话筒', '平均音分', '音分标准差', '核对', '证据试听']) {
    const th = element('th', label);
    th.scope = 'col';
    header.append(th);
  }
  const body = table.createTBody();

  notes.forEach((note, index) => {
    const row = body.insertRow();

    const labelCell = row.insertCell();
    const labelButton = element('button', note.label);
    labelButton.type = 'button';
    labelButton.className = 'note-label-btn';
    labelButton.setAttribute('aria-label', '试听音符 ' + note.label + ' 的支撑话筒证据');
    labelButton.addEventListener('click', () => evidence?.selectNote(index));
    labelCell.append(labelButton);

    row.insertCell().textContent = note.start.toFixed(2) + '–' + note.end.toFixed(2);

    const channelCell = row.insertCell();
    channelCell.append(channelBadge(note.channel));

    row.insertCell().textContent = note.bias.toFixed(1);
    row.insertCell().textContent = note.spread.toFixed(1);

    const reviewCell = row.insertCell();
    if (note.review) {
      const badge = element('span', '待核');
      badge.className = 'badge-review';
      badge.title = (note.reviewRanges || []).map(r => r.message).join(' ');
      reviewCell.append(badge);
    } else {
      reviewCell.textContent = '稳定';
    }

    const evidenceCell = row.insertCell();
    const play = element('button', '▶ 证据试听');
    play.type = 'button';
    play.className = 'ev-note-btn';
    play.dataset.noteIndex = String(index);
    play.setAttribute('aria-label', '从 ' + note.start.toFixed(2) + ' s 的标出位置播放 ' +
      (note.channel === 'left' ? '左话筒' : note.channel === 'right' ? '右话筒' : '该声道') + ' 原始样点');
    play.addEventListener('click', () => evidence?.selectNote(index));
    evidenceCell.append(play);
  });

  wrap.append(table);
  box.append(wrap);

  const hint = element('p', '每行的“证据试听”使用该音符自己判定的支撑话筒，并从该音符标出的源位置开始；切换原声与单路时位置保持一致，左右归属不从上一音沿用。');
  hint.className = 'ev-hint';
  box.append(hint);
  return box;
}
