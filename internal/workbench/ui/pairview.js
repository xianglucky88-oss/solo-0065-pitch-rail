import { element } from './dom.js';
import { table } from './table.js';
import { twin } from './twin.js';
import { choices } from './pairchoice.js';

const clock = s => `${s.toFixed(2)} s`;
const level = hz => Math.log2(hz);

function noteLevel(take, note) {
  const frames = take.frames.filter(f => f.hz !== null && f.time >= note.start && f.time <= note.end);
  return frames.reduce((sum, f) => sum + level(f.hz), 0) / Math.max(1, frames.length);
}

// Two rows share one fraction axis: each take fills its own row, so matched
// notes hold the same fraction in both rows even when starts, note lengths
// and rests differ. Clicking a note seeks to its middle.
function chart(takes, seek) {
  const canvas = element('canvas');
  canvas.width = 840;
  canvas.height = 340;
  canvas.setAttribute('role', 'img');
  canvas.setAttribute('aria-label', '两遍音高、时长与休止对照，点音符中间试听');
  const ctx = canvas.getContext('2d');
  const levels = takes.flatMap(t => t.frames.filter(f => f.hz !== null).map(f => level(f.hz)));
  const low = Math.min(...levels), high = Math.max(...levels);
  const left = 70, width = 742, tops = [40, 190], height = 96;
  ctx.font = '12px system-ui';
  takes.forEach((take, i) => {
    const top = tops[i], span = take.duration || 1;
    ctx.strokeStyle = '#4a6570';
    ctx.strokeRect(left, top, width, height);
    ctx.fillStyle = '#c7dce5';
    ctx.fillText(`第 ${i + 1} 遍 · ${span.toFixed(2)} s · A4=${take.a4} Hz`, left, top - 10);
    ctx.fillText(`${(2 ** high).toFixed(0)} Hz`, 4, top + 12);
    ctx.fillText(`${(2 ** low).toFixed(0)} Hz`, 4, top + height - 4);
    for (const note of take.notes) {
      const x0 = left + width * note.start / span, x1 = left + width * note.end / span, w = Math.max(2, x1 - x0);
      ctx.fillStyle = 'rgba(155,217,238,.20)';
      ctx.fillRect(x0, top, w, height);
      ctx.strokeStyle = '#9bd9ee';
      ctx.strokeRect(x0, top, w, height);
      ctx.fillStyle = '#e8f4f8';
      ctx.fillText(note.label, Math.min(x0 + 3, x1 - 20), top + 13);
      const y = top + height - 10 - (height - 24) * (noteLevel(take, note) - low) / Math.max(.1, high - low);
      ctx.fillStyle = '#ffd479';
      ctx.fillRect(x0, y, w, 2);
    }
  });
  const wrap = element('div');
  wrap.className = 'chart';
  const cursor = element('div');
  cursor.className = 'cursor';
  cursor.hidden = true;
  wrap.append(canvas, cursor);
  wrap.show = (which, time) => {
    const span = takes[which].duration || 1;
    cursor.hidden = false;
    cursor.style.left = `${(left + width * Math.min(1, Math.max(0, time / span))) / canvas.width * 100}%`;
    cursor.style.top = `${tops[which] / canvas.height * 100}%`;
    cursor.style.height = `${height / canvas.height * 100}%`;
    cursor.title = `第 ${which + 1} 遍 ${clock(time)}`;
  };
  canvas.addEventListener('click', event => {
    const box = canvas.getBoundingClientRect();
    const x = (event.clientX - box.left) / box.width * canvas.width;
    const y = (event.clientY - box.top) / box.height * canvas.height;
    const which = y >= tops[1] - 10 ? 1 : 0;
    if (x < left || x > left + width) return;
    const span = takes[which].duration || 1;
    const at = (x - left) / width * span;
    seek(which, at, event.shiftKey || event.altKey);
  });
  return wrap;
}

export function pairView(result, rerun) {
  const box = element('div');
  const head = element('p');
  head.className = result.pending ? 'warning' : 'notice';
  head.textContent = result.message;
  box.append(head);

  const aligned = !result.pending;
  const pairs = result.pairs.map(pair => [{ start: pair.startA, end: pair.endA }, { start: pair.startB, end: pair.endB }]);
  const media = result.takes.map(take => {
    const audio = element('audio');
    audio.preload = 'metadata';
    audio.src = `data:audio/wav;base64,${take.wav}`;
    audio.controls = true;
    return audio;
  });
  const status = element('span');
  status.className = 'readout';
  status.setAttribute('role', 'status');
  const gap = element('p');
  gap.className = 'gap';
  gap.hidden = true;
  const radios = result.takes.map((take, i) => {
    const radio = element('input');
    radio.type = 'radio';
    radio.name = 'take';
    radio.checked = i === 0;
    radio.addEventListener('change', () => {
      if (radio.checked) player.activate(i);
    });
    return radio;
  });
  let player = null;
  player = twin({
    media,
    pairs: aligned ? pairs : [],
    onChange: (which, time) => {
      radios[which].checked = true;
      view.show(which, time);
      status.textContent = `第 ${which + 1} 遍 · ${clock(time)}`;
    },
    onGap: (which, text) => {
      if (omittedAt(which, media[which].currentTime)) {
        explain(which, media[which].currentTime);
      } else {
        gap.hidden = false;
        gap.textContent = `第 ${which + 1} 遍：${text}（${clock(media[which].currentTime)}）。`;
      }
    }
  });
  const omissions = result.selected ? [result.selected.omittedA, result.selected.omittedB] : [[], []];
  media.forEach((audio, i) => {
    const follow = () => {
      if (player.index === i) player.emit();
    };
    audio.addEventListener('timeupdate', follow);
    audio.addEventListener('seeked', follow);
    audio.addEventListener('loadedmetadata', follow);
    audio.addEventListener('play', follow);
  });
  const omittedAt = (which, time) => {
    for (const index of omissions[which]) {
      const note = result.takes[which].notes[index];
      if (time >= note.start && time <= note.end) return note;
    }
    return null;
  };
  const explain = (which, time) => {
    const note = omittedAt(which, time);
    gap.hidden = false;
    gap.textContent = note
      ? `第 ${which + 1} 遍：${clock(time)} 是 ${note.label}（${note.start.toFixed(2)}–${note.end.toFixed(2)} s），但第 ${2 - which} 遍漏掉了它，没有可切的对应位置。`
      : `第 ${which + 1} 遍：${clock(time)} 是休止，另一遍没有对应位置。`;
  };
  const view = chart(result.takes, (which, time, shift) => {
    gap.hidden = true;
    player.activate(which);
    const take = result.takes[which];
    const note = take.notes.find(n => time >= n.start && time <= n.end);
    if (note) {
      player.seek(note.start + (note.end - note.start) / 2);
      if (omittedAt(which, time)) explain(which, note.start + (note.end - note.start) / 2);
    } else {
      player.seek(time);
      explain(which, time);
    }
    if (!shift) return;
    if (!aligned) {
      explain(which, time);
      gap.textContent = '对应关系待核，暂不能按同比例切到另一遍；请先在下方选定一种说法。';
      return;
    }
    player.swap();
  });

  const bar = element('div');
  bar.className = 'toolbar';
  const play = element('button', '播放当前遍');
  play.type = 'button';
  play.addEventListener('click', () => {
    gap.hidden = true;
    player.play();
    player.emit();
  });
  const swap = element('button', '切到另一遍（保持对应音内比例）');
  swap.type = 'button';
  swap.disabled = !aligned;
  swap.title = aligned ? '在当前对应音内按同一比例切到另一遍' : '待核：先选定或改正对应关系';
  swap.addEventListener('click', () => {
    gap.hidden = true;
    player.swap();
  });
  bar.append(play, swap, status);

  const jump = element('div');
  jump.className = 'inline';
  jump.append(element('span', '点音符中间：'));
  result.pairs.forEach((pair, i) => {
    const button = element('button', `第 ${i + 1} 对 ${pair.labelA} ↔ ${pair.labelB}`);
    button.type = 'button';
    button.disabled = !aligned;
    button.title = '定位到该音中间；切到另一遍落在对应音同比例处，再切回仍回原处';
    button.addEventListener('click', () => {
      gap.hidden = true;
      const own = pairs[i][player.index];
      player.seek(own.start + (own.end - own.start) / 2);
    });
    jump.append(button);
  });

  const cards = element('div');
  cards.className = 'takes';
  result.takes.forEach((take, i) => {
    const card = element('figure');
    const pick = element('label');
    pick.append(radios[i], document.createTextNode(`试听第 ${i + 1} 遍未变速原声`));
    card.append(
      element('figcaption', `第 ${i + 1} 遍 · ${take.duration.toFixed(2)} s · 基准 A4=${take.a4} Hz`),
      pick,
      media[i]
    );
    cards.append(card);
  });

  const pairBox = element('div');
  pairBox.append(element('h3', '对应音与两遍各自的偏差'));
  pairBox.append(table(
    ['对应音', '第一遍区间 (s)', '第二遍区间 (s)', '第一遍音分（以第一遍 A4 为 0）', '第二遍音分（以第二遍 A4 为 0）', '两遍音分差', '绝对音高差 (音分)'],
    result.pairs.map(pair => [
      `${pair.labelA} / ${pair.labelB}`,
      `${pair.startA.toFixed(2)}–${pair.endA.toFixed(2)}`,
      `${pair.startB.toFixed(2)}–${pair.endB.toFixed(2)}`,
      pair.centsA.toFixed(1),
      pair.centsB.toFixed(1),
      pair.delta.toFixed(1),
      pair.absDelta.toFixed(1)
    ])
  ));
  const verdict = element('p');
  verdict.className = 'verdict';
  if (result.pairs.length) {
    const sharpestInB = result.pairs.reduce((best, pair) => (pair.centsB > best.centsB ? pair : best));
    const absolute = result.pairs.reduce((best, pair) => (pair.absDelta > best.absDelta ? pair : best));
    verdict.append(
      element('strong', '偏高判断：'),
      document.createTextNode(
        `只看各自基准时，第二遍偏高最多的是 ${sharpestInB.labelB}（${sharpestInB.centsB.toFixed(1)} 音分）。` +
        `按绝对音高（两遍基准差也算进去）比较，第二遍相对第一遍抬得最多的是 ${absolute.labelB}（${absolute.absDelta.toFixed(1)} 音分）。` +
        '“两遍音分差”混合了各自基准差，不能当作走音幅度；“绝对音高差”才是同一音在两遍间的实际升高或降低。'
      )
    );
  }

  const omitted = element('div');
  omitted.className = 'omissions';
  for (const which of [0, 1]) {
    for (const index of omissions[which]) {
      const note = result.takes[which].notes[index];
      omitted.append(element('p', `漏奏：第 ${2 - which} 遍没有奏出第 ${which + 1} 遍的 ${note.label}（${note.start.toFixed(2)}–${note.end.toFixed(2)} s）；该音不参与音分比对，也没有可切入的对齐位置。`));
    }
  }
  if (!omitted.childElementCount) {
    omitted.append(element('p', result.pending ? '待核：先选定对应关系，才能确定哪次 A4 属于漏奏。' : '两遍之间没有漏奏的音。'));
  }

  const confirmed = element('div');
  confirmed.className = 'inline';
  if (!result.pending) {
    const again = element('button', '重新核对对应关系');
    again.type = 'button';
    again.addEventListener('click', () => rerun(null));
    confirmed.append(again);
  }

  box.append(view, bar, gap, jump, cards, pairBox, verdict, omitted, confirmed);
  if (result.pending) box.append(choices(result, rerun));
  return box;
}
