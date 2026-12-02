import { get, run } from './http.js';
import { mount } from './form.js';
import { editor } from './request.js';
import { status } from './status.js';
import { download } from './download.js';
import { present } from './result.js';
import { bindAsset } from './asset.js';

const byId = id => document.getElementById(id);
const form = byId('controls');
const save = byId('save');
const target = byId('result');
const message = status(byId('status'));
const report = error => message(error.message, true);

const setFields = mount(form, (key, value) => {
  try {
    edit.write({
      ...edit.read(),
      [key]: value
    });
  } catch (error) {
    report(error);
  }
});
const edit = editor(byId('request'), byId('json-file'), setFields, report);
const set = value => {
  edit.write(value);
  setFields(value);
};

let output,
  lastInput = null,
  mode = 'review',
  context = {},
  proofMeta = new Map(),
  revision = 0;

const modeReviewBtn = byId('mode-review');
const modeClassicBtn = byId('mode-classic');

function syncModeSwitch() {
  for (const [btn, active] of [[modeReviewBtn, mode === 'review'], [modeClassicBtn, mode === 'classic']]) {
    btn.classList.toggle('active', active);
    btn.setAttribute('aria-pressed', active ? 'true' : 'false');
  }
}

function render() {
  if (output && lastInput) {
    present(target, output, lastInput, { mode, context });
  }
}

const reportFor = (error, id) => {
  if (id === revision) report(error);
};

async function process(input) {
  const id = ++revision;
  lastInput = input;
  save.disabled = true;
  message('处理中…');
  try {
    const data = await run(input);
    if (id !== revision) return;
    output = data;
    render();
    save.disabled = false;
    message(mode === 'review' ? '复核完成' : '处理完成');
  } catch (error) {
    reportFor(error, id);
  }
}

async function loadProof(id) {
  const meta = proofMeta.get(id);
  context = meta ? { title: meta.title, expect: meta.expect } : {};
  mode = 'review';
  syncModeSwitch();
  try {
    message(`载入校样：${meta?.title || id}`);
    const input = await get(`/api/proof?id=${encodeURIComponent(id)}`);
    set(input);
    await process(input);
  } catch (error) {
    report(error);
  }
}

async function loadClassicDemo() {
  const id = ++revision;
  mode = 'classic';
  context = {};
  syncModeSwitch();
  try {
    const input = await get('/api/demo');
    if (id !== revision) return;
    set(input);
    await process(input);
  } catch (error) {
    reportFor(error, id);
  }
}

form.addEventListener('submit', event => {
  event.preventDefault();
  try {
    process(edit.read());
  } catch (error) {
    report(error);
  }
});

byId('demo').addEventListener('click', loadClassicDemo);
modeReviewBtn.addEventListener('click', () => {
  mode = 'review';
  syncModeSwitch();
  render();
  message('已切换到单声部复核模式');
});
modeClassicBtn.addEventListener('click', () => {
  mode = 'classic';
  syncModeSwitch();
  render();
  message('已切换到经典音高轨模式');
});
document.getElementById('proof-buttons').addEventListener('click', event => {
  const btn = event.target.closest('button[data-proof]');
  if (btn) loadProof(btn.dataset.proof);
});
save.addEventListener('click', () => download('pitch-rail-result.json', JSON.stringify(output, null, 2)));
bindAsset(byId('asset'), edit.read, set, process, report);

async function boot() {
  try {
    const proofs = await get('/api/proofs');
    proofMeta = new Map(proofs.map(p => [p.id, p]));
    for (const btn of document.querySelectorAll('button[data-proof]')) {
      const meta = proofMeta.get(btn.dataset.proof);
      if (meta) btn.title = meta.summary;
    }
  } catch {
    // 元数据失败不影响直接载入校样。
  }
  await loadProof('main');
}
boot();
