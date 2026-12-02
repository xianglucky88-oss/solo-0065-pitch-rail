import { element, labeled } from './dom.js';

// 计时校正表单：开关 + 若干「源样点边界 / 实测时间」记录行。
// 记录的重复、逆序或覆盖不足由后端拒绝，前端只负责收集与回显。
export function mountCalibration(container, onChange, onError) {
  const box = element('div');
  box.className = 'calibration';

  const toggle = element('input');
  toggle.type = 'checkbox';
  const toggleLabel = labeled('启用计时校正（独立计时器标记）', toggle);
  toggleLabel.className = 'inline';
  box.append(toggleLabel);

  const rows = element('div');
  rows.className = 'anchor-rows';
  box.append(rows);

  const add = element('button', '添加校正记录');
  add.type = 'button';
  box.append(add);

  container.append(box);

  const readRows = () => Array.from(rows.children).map(row => ({
    sample: Number(row.querySelector('.anchor-sample').value),
    time: Number(row.querySelector('.anchor-time').value)
  })).filter(a => Number.isFinite(a.sample) && Number.isFinite(a.time));

  function emit() {
    try {
      onChange({
        calibrated: toggle.checked,
        anchors: toggle.checked ? readRows() : []
      });
    } catch (error) {
      onError(error);
    }
  }

  function addRow(sample = '', time = '') {
    const row = element('div');
    row.className = 'anchor-row';
    const sampleInput = element('input');
    sampleInput.type = 'number';
    sampleInput.min = '0';
    sampleInput.step = '1';
    sampleInput.placeholder = '源样点';
    sampleInput.className = 'anchor-sample';
    sampleInput.value = sample;
    const timeInput = element('input');
    timeInput.type = 'number';
    timeInput.min = '0';
    timeInput.step = '0.001';
    timeInput.placeholder = '实测秒';
    timeInput.className = 'anchor-time';
    timeInput.value = time;
    const remove = element('button', '删除');
    remove.type = 'button';
    for (const input of [sampleInput, timeInput]) {
      input.addEventListener('change', emit);
    }
    remove.addEventListener('click', () => {
      row.remove();
      emit();
    });
    row.append(sampleInput, timeInput, remove);
    rows.append(row);
  }

  add.addEventListener('click', () => {
    addRow();
  });
  toggle.addEventListener('change', emit);

  // 初次挂载给出三行空记录，便于直接填入三处标记。
  for (let i = 0; i < 3; i += 1) addRow();

  return function sync(input) {
    toggle.checked = Boolean(input.calibrated);
    rows.replaceChildren();
    const anchors = Array.isArray(input.anchors) ? input.anchors : [];
    if (anchors.length) {
      for (const a of anchors) addRow(String(a.sample), String(a.time));
    } else {
      for (let i = 0; i < 3; i += 1) addRow();
    }
  };
}
