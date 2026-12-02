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
const bendMode = byId('bend-mode');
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
  revision = 0;
const reportFor = (error, id) => {
  if (id === revision) report(error);
};
async function process(input) {
  const id = ++revision;
  save.disabled = true;
  message('处理中…');
  try {
    // 模式开关作为请求的一部分；后端无论是否带标志都会返回 review 复核报告，
    // 前端在检出推弦时即展示复核标注。
    input.bendReview = bendMode.checked;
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
  bendMode.checked = false;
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
async function loadBendProof() {
  try {
    message('载入推弦校样…');
    const input = await get('/api/bend-proof');
    bendMode.checked = true;
    set(input);
    await process(input);
  } catch (error) {
    report(error);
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
byId('bend-proof').addEventListener('click', loadBendProof);
bendMode.addEventListener('change', () => {
  try {
    process(edit.read());
  } catch (error) {
    report(error);
  }
});
save.addEventListener('click', () => download('pitch-rail-result.json', JSON.stringify(output, null, 2)));
bindAsset(byId('asset'), edit.read, set, process, report);
reset();
