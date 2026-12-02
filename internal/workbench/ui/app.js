import { get, run, runPair } from './http.js';
import { mount } from './form.js';
import { editor } from './request.js';
import { status } from './status.js';
import { download } from './download.js';
import { present } from './result.js';
import { bindAsset } from './asset.js';
import { pairView } from './pairview.js';

const byId = id => document.getElementById(id);
const form = byId('controls');
const save = byId('save');
const target = byId('result');
const message = status(byId('status'));
const report = error => message(error.message, true);

let revision = 0;
let output = null;

const setFields = mount(form, (key, value) => {
  try {
    edit.write({ ...edit.read(), [key]: value });
  } catch (error) {
    report(error);
  }
});
const edit = editor(byId('request'), byId('json-file'), setFields, report);
const set = value => {
  edit.write(value);
  setFields(value);
};
const reportFor = (error, id) => {
  if (id === revision) report(error);
};

async function process(input) {
  const id = ++revision;
  save.disabled = true;
  message('处理中…');
  try {
    const data = await run(input);
    if (id !== revision) return;
    present(target, data, input, replacement => {
      set(replacement);
      return process(replacement);
    });
    output = data;
    save.disabled = false;
    message('处理完成');
  } catch (error) {
    reportFor(error, id);
  }
}

async function reset() {
  const id = ++revision;
  try {
    const input = await get('/api/demo');
    if (id === revision) {
      set(input);
      await process(input);
    }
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
byId('demo').addEventListener('click', reset);
save.addEventListener('click', () => download('pitch-rail-result.json', JSON.stringify(output, null, 2)));
bindAsset(byId('asset'), edit.read, set, process, report);

let pairBusy = 0;

async function drawPair(request, note) {
  const id = ++pairBusy;
  message(note);
  try {
    const result = await runPair(request);
    if (id !== pairBusy) return;
    pairText.value = JSON.stringify(request, null, 2);
    target.replaceChildren(
      pairView(result, mapping =>
        drawPair(mapping ? { takes: request.takes, mapping } : { takes: request.takes }, mapping ? '正在按选定的对应重算…' : '正在重新核对…')
      )
    );
    message(result.pending ? '待核：请选定或改正对应关系' : '处理完成', result.pending);
  } catch (error) {
    if (id === pairBusy) report(error);
  }
}

async function phrasal(path) {
  try {
    const request = await get(path);
    pairText.value = JSON.stringify(request, null, 2);
    drawPair(request, path === '/api/pair/control' ? '正在处理无 E5 对照…' : '正在处理短句示例…');
  } catch (error) {
    report(error);
  }
}

const pairText = byId('pairrequest');
const pick = async (file, a4) => {
  if (!file) throw new Error('需要两段 PCM16 WAV');
  if (file.size > 2400000) throw new Error('WAV 文件过大');
  const bytes = new Uint8Array(await file.arrayBuffer());
  let text = '';
  for (let i = 0; i < bytes.length; i += 8192) text += String.fromCharCode(...bytes.subarray(i, i + 8192));
  return { wav: btoa(text), a4, low: 80, high: 900, threshold: .74, hopMs: 20 };
};

byId('pair-phrase').addEventListener('click', () => phrasal('/api/pair/demo'));
byId('pair-control').addEventListener('click', () => phrasal('/api/pair/control'));
byId('pair-json').addEventListener('click', () => {
  try {
    const request = JSON.parse(pairText.value);
    if (!request || typeof request !== 'object' || !Array.isArray(request.takes) || request.takes.length !== 2) throw new Error('请输入含两段 takes 的 JSON 对象');
    drawPair(request, '正在处理两份录音…');
  } catch (error) {
    report(error);
  }
});
byId('pair-run').addEventListener('click', async () => {
  try {
    const a4a = Number(byId('a4-a').value);
    const a4b = Number(byId('a4-b').value);
    const takes = [await pick(byId('media-a').files[0], a4a), await pick(byId('media-b').files[0], a4b)];
    drawPair({ takes }, '正在处理两份录音…');
  } catch (error) {
    report(error);
  }
});

for (const tab of document.querySelectorAll('.tabs button')) {
  tab.addEventListener('click', () => {
    for (const other of document.querySelectorAll('.tabs button')) other.setAttribute('aria-pressed', String(other === tab));
    const pairing = tab.dataset.mode === 'pair';
    byId('pairasset').hidden = !pairing;
    byId('asset').hidden = pairing;
    byId('singlejson').hidden = pairing;
    form.hidden = pairing;
    byId('run').hidden = pairing;
    byId('demo').hidden = pairing;
    byId('save').hidden = pairing;
    if (pairing) {
      revision++;
      target.replaceChildren(Object.assign(document.createElement('p'), { textContent: '选择短句示例、无 E5 对照，或用两段 WAV 对照。' }));
      message('两遍对照');
    } else {
      reset();
    }
  });
}

get('/api/pair/demo')
  .then(request => {
    pairText.value = JSON.stringify(request, null, 2);
  })
  .catch(error => report(error));
reset();
