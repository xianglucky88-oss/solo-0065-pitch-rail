import { get } from './http.js';
import { element } from './dom.js';
import { download } from './download.js';

const byId = id => document.getElementById(id);
const statusEl = byId('status');
const setStatus = (text, isError = false) => {
  statusEl.textContent = text;
  statusEl.classList.toggle('error', isError);
};

let sessionId = null;
let state = null;

async function loadProof(mode) {
  setStatus('生成校样并对齐中…');
  try {
    const data = await get('/api/rehearsal/proof', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ mode })
    });
    sessionId = data.session;
    state = data.state;
    byId('csv').disabled = false;
    byId('listen').disabled = false;
    render();
    setStatus('校样已载入');
  } catch (error) {
    setStatus(error.message, true);
  }
}

async function post(path, payload) {
  return get(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload)
  });
}

function renderClips() {
  const host = byId('clips');
  host.replaceChildren();
  const list = element('ul');
  for (const clip of state.clips) {
    const li = element('li');
    const span = element('span');
    if (clip.status === 'pending') {
      span.textContent = `${clip.id}：待核，可能起点 ${clip.low}..${clip.high}，可解释落点 ${clip.candidates.join('、')}`;
    } else {
      span.textContent = `${clip.id}：已定位，排练帧 ${clip.spanFrom}..${clip.spanTo}（起点 ${clip.start}，共 ${clip.frames} 帧）`;
    }
    li.append(span);
    list.append(li);
  }
  host.append(list);
}

function renderNotes() {
  const host = byId('notes');
  host.replaceChildren();
  if (!state.notes.length) {
    host.append(element('p', '暂无可显示音符'));
    return;
  }
  const tab = element('table');
  const head = tab.createTHead().insertRow();
  for (const label of ['音符', '起点(s)', '终点(s)', '帧数']) {
    const th = element('th', label);
    th.scope = 'col';
    head.append(th);
  }
  const body = tab.createTBody();
  for (const n of state.notes) {
    const tr = body.insertRow();
    for (const v of [n.label, n.start.toFixed(3), n.end.toFixed(3), String(n.frames)]) {
      tr.insertCell().textContent = v;
    }
  }
  host.append(tab);
}

function frameStatus(f) {
  if (!f.hasSource) return '缺录（无源帧）';
  if (f.midi !== null && f.midi !== undefined) return f.note;
  return f.silent ? '录到的静音' : '无音高';
}

function renderFrames() {
  const host = byId('frames');
  host.replaceChildren();
  const tab = element('table');
  const head = tab.createTHead().insertRow();
  for (const label of ['中心帧', '秒', '来源段', '零基帧号', '音高', '状态']) {
    const th = element('th', label);
    th.scope = 'col';
    head.append(th);
  }
  const body = tab.createTBody();
  for (const f of state.frames) {
    const tr = body.insertRow();
    tr.insertCell().textContent = String(f.frame);
    tr.insertCell().textContent = f.time.toFixed(3);
    tr.insertCell().textContent = f.clip || '';
    tr.insertCell().textContent = f.hasSource ? String(f.srcFrame) : '';
    tr.insertCell().textContent = f.hz ? `${f.note} (${f.hz.toFixed(1)} Hz)` : '';
    tr.insertCell().textContent = frameStatus(f);
  }
  host.append(tab);
}

function render() {
  byId('timeline-info').textContent =
    `时间轴共 ${state.timeline} 帧（${(state.timeline / 8000).toFixed(3)} 秒），帧间隔 10 ms。`;
  renderClips();
  renderNotes();
  renderFrames();
}

byId('proof-unique').addEventListener('click', () => loadProof('unique'));
byId('proof-periodic').addEventListener('click', () => loadProof('periodic'));

byId('choice-form').addEventListener('submit', async event => {
  event.preventDefault();
  if (!sessionId) return setStatus('请先载入校样', true);
  try {
    state = await post(`/api/rehearsal/${sessionId}/choice`, {
      from: Number(byId('choice-from').value),
      to: Number(byId('choice-to').value),
      clip: byId('choice-clip').value
    });
    render();
    setStatus('改选已确认，试听、音高与下载使用同一版选源');
  } catch (error) {
    setStatus(error.message, true);
  }
});

byId('confirm-form').addEventListener('submit', async event => {
  event.preventDefault();
  if (!sessionId) return setStatus('请先载入校样', true);
  try {
    state = await post(`/api/rehearsal/${sessionId}/confirm`, {
      clip: byId('confirm-clip').value,
      start: Number(byId('confirm-start').value)
    });
    render();
    setStatus('落点已确认');
  } catch (error) {
    setStatus(error.message, true);
  }
});

byId('listen').addEventListener('click', () => {
  if (!sessionId) return;
  const frame = Number(byId('listen-frame').value) || 0;
  const player = byId('player');
  player.src = `/api/rehearsal/${sessionId}/listen?frame=${frame}`;
  player.play().catch(() => {});
  setStatus(`从排练帧 ${frame} 按当前选源试听`);
});

byId('csv').addEventListener('click', async () => {
  if (!sessionId) return;
  const response = await fetch(`/api/rehearsal/${sessionId}/frames.csv`);
  if (!response.ok) {
    const data = await response.json().catch(() => ({}));
    return setStatus(data.error || 'CSV 下载失败', true);
  }
  download('rehearsal-frames.csv', await response.text(), 'text/csv;charset=utf-8');
});
