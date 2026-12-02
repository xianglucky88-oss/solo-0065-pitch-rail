import { element } from './dom.js';

// Both readings of the E5-less control are equally faithful to the recording,
// so the listener must choose one. A raw note index is not a usable choice, so
// each row states what changes: which heard A4 carries the later A4's timing.
export function choices(result, rerun) {
  const box = element('fieldset');
  box.className = 'choices';
  box.append(element('legend', `待核：${result.options.length} 种对应关系都成立`));
  box.append(element('p', '录音里没有能锚定配对的 E5；两遍各自的 A4 又分别围绕自己的基准，音高与时长都分不出哪次 A4 对应哪次。请选定一种说法，或改写高级 JSON 的 mapping 后重跑。'));
  const name = `reading-${Math.random().toString(36).slice(2, 8)}`;
  result.options.forEach((option, i) => {
    const row = element('label');
    const radio = element('input');
    radio.type = 'radio';
    radio.name = name;
    radio.value = String(i);
    const pairs = option.matches.map(m => {
      const a = result.takes[0].notes[m.a], b = result.takes[1].notes[m.b];
      return `${a.label}（第一遍 ${a.start.toFixed(2)} s）↔ ${b.label}（第二遍 ${b.start.toFixed(2)} s）`;
    });
    const missed = [
      ...option.omittedA.map(a => `第二遍漏掉第一遍的 ${result.takes[0].notes[a].label}（${result.takes[0].notes[a].start.toFixed(2)} s）`),
      ...option.omittedB.map(b => `第一遍漏掉第二遍的 ${result.takes[1].notes[b].label}（${result.takes[1].notes[b].start.toFixed(2)} s）`)
    ];
    const body = element('span');
    body.append(
      document.createTextNode(`说法 ${i + 1}：${pairs.join('；')}`),
      element('br'),
      document.createTextNode(`  ${missed.join('；') || '两遍没有漏奏'}；被漏掉的音不参与配对。`)
    );
    row.append(radio, body);
    box.append(row);
  });
  const bar = element('div');
  bar.className = 'inline';
  const apply = element('button', '用选定的说法作为新对应');
  apply.type = 'button';
  const hint = element('span');
  hint.className = 'error';
  apply.addEventListener('click', () => {
    const chosen = box.querySelector(`input[name="${name}"]:checked`);
    if (!chosen) {
      hint.textContent = '请先选定一种说法。';
      return;
    }
    hint.textContent = '';
    rerun(result.options[Number(chosen.value)].matches.map(m => [m.a, m.b]));
  });
  bar.append(apply, hint);
  box.append(bar);
  return box;
}
