import { element } from './dom.js';
import { download } from './download.js';
import { get, post } from './http.js';
import { mountLane } from './lane.js';
import { edgeGrid, snapTime, noteOptions, fileToBase64, readTextFile } from './wave.js';

const DRAFT_FORMAT = 'pitch-rail-approval-draft';

function h(tag, cls, text) {
  const node = element(tag, text);
  if (cls) node.className = cls;
  return node;
}
function shortFp(fp) {
  return (fp || '').replace('sha256:', '').slice(0, 16) || '未知';
}
function centsText(c) {
  return c == null ? '留空' : c.toFixed(1);
}
function kindText(kind) {
  return kind === 'label' ? '音名互相排斥' : kind === 'boundary' ? '边界位置互相排斥' : '边界与音名同时排斥';
}

export function mountReview(root, ctx) {
  const { input, result, report, range, audio } = ctx;
  const frames = result.frames || [];
  const baseNotes = result.notes || [];
  const source = result.source || { fingerprint: '', duration: 0, rate: 0, channels: 1 };
  const hopSec = (input.hopMs || 20) / 1000;
  const grid = edgeGrid(frames, hopSec);
  const duration = source.duration || (frames.at(-1)?.time ?? 0) + hopSec;
  const params = {
    a4: input.a4 ?? 440, low: input.low ?? 80, high: input.high ?? 900,
    threshold: input.threshold ?? 0.74, hopMs: input.hopMs ?? 20
  };

  const state = {
    teacher: (() => { try { return localStorage.getItem('pitch-rail-teacher') || ''; } catch { return ''; } })(),
    segments: baseNotes.map((n, i) => ({ id: `base-${i}`, label: n.label, start: n.start, end: n.end, origin: i, kind: 'estimate' })),
    selectedId: null,
    cents: new Map(),
    ops: [],
    seq: 0,
    resolutions: {},
    mergeCtx: null,
    merge: null,
    scenarioCache: null,
    enrichTimer: null,
    enrichSeq: 0
  };

  root.append(h('h2', 'review-title', '核准稿 · 双师交接'));
  root.append(h('p', 'review-intro',
    '两位老师基于同一份初始估计各自离线批改：沿原音波形拆分或移动音符边界、订正音名，另存 JSON 核准稿；接手人带回同一源 WAV 与两份稿子即可合并，冲突段由人选定后才形成核准值。'));

  // ---------- 区块一：我的核准稿 ----------
  const editorBlock = h('section', 'review-block');
  const editorHead = h('div', 'block-head');
  editorHead.append(h('h3', null, '① 我的核准稿（拆分 / 移边界 / 订正音名）'));
  const chip = h('span', 'source-chip', `源样点 ${shortFp(source.fingerprint)}${source.rate ? ` · ${source.rate}Hz` : ''} · ${duration.toFixed(2)}s`);
  editorHead.append(chip);
  editorBlock.append(editorHead);

  const teacherRow = h('div', 'inline');
  const teacherLabel = h('label', 'teacher-field');
  teacherLabel.append(document.createTextNode('老师署名 '));
  const teacherInput = h('input');
  teacherInput.type = 'text';
  teacherInput.id = 'teacher-name';
  teacherInput.value = state.teacher;
  teacherInput.placeholder = '例如：王老师';
  teacherLabel.append(teacherInput);
  const saveBtn = h('button', 'primary', '另存核准稿（JSON）');
  saveBtn.type = 'button';
  saveBtn.id = 'save-draft';
  const resetBtn = h('button', null, '恢复为初始估计');
  resetBtn.type = 'button';
  resetBtn.id = 'reset-edit';
  teacherRow.append(teacherLabel, saveBtn, resetBtn);
  editorBlock.append(teacherRow);

  const laneHost = h('div', 'lane-host');
  editorBlock.append(laneHost);

  const editControls = h('div', 'inline edit-controls');
  const splitLabel = h('label', 'split-time-label');
  splitLabel.append(document.createTextNode('拆分时刻 (s) '));
  const splitTime = h('input');
  splitTime.type = 'number';
  splitTime.step = '0.01';
  splitTime.min = '0';
  splitTime.id = 'split-time';
  splitTime.value = '0.30';
  splitLabel.append(splitTime);
  const splitBtn = h('button', 'btn-small', '在该时刻拆分选中段');
  splitBtn.type = 'button';
  splitBtn.id = 'split-btn';
  const snapLabel = h('label', 'check-label');
  const snapCheck = h('input');
  snapCheck.type = 'checkbox';
  snapCheck.id = 'snap-grid';
  snapCheck.checked = true;
  snapLabel.append(snapCheck, document.createTextNode(' 吸附帧边界'));
  const hoverReadout = h('span', 'hover-readout', '移动光标可读时间');
  editControls.append(splitLabel, splitBtn, snapLabel, hoverReadout);
  editorBlock.append(editControls);
  editorBlock.append(h('p', 'hint', '操作：点击波形中的音符段选中；双击段在光标处拆分；拖动段两端的浅色拖柄移动边界（相邻段边界联动）。表格中可直接订正音名。'));

  const editorMsg = h('p', 'inline-msg', '');
  editorBlock.append(editorMsg);

  const tableScroll = h('div', 'scroll approval-scroll');
  const approvalTable = document.createElement('table');
  approvalTable.className = 'approval-table';
  const aHead = approvalTable.createTHead().insertRow();
  for (const name of ['核准音名', '实际区间 (s)', '核准音分', '有效帧', '编辑', '试听']) {
    const th = h('th', null, name);
    th.scope = 'col';
    aHead.append(th);
  }
  const aBody = approvalTable.createTBody();
  tableScroll.append(approvalTable);
  editorBlock.append(tableScroll);
  root.append(editorBlock);

  // ---------- 区块二：交接合并 ----------
  const handoffBlock = h('section', 'review-block');
  handoffBlock.append(h('h3', null, '② 两份离线稿交接 · 合并接收与冲突裁决'));
  handoffBlock.append(h('p', 'hint',
    '选择两位老师另存的核准稿 JSON；源录音可留空（默认使用当前已载入并分析的同一 WAV）。系统按样点指纹核对：文件名相同但样点不同的旧稿会被拒绝。'));
  const fileGrid = h('div', 'file-grid');
  const wavLabel = h('label', 'file-field');
  wavLabel.append(document.createTextNode('接手的源录音 WAV（可选）'));
  const wavFile = h('input');
  wavFile.type = 'file';
  wavFile.id = 'handoff-wav';
  wavFile.accept = '.wav,audio/wav';
  wavLabel.append(wavFile);
  const aLabel = h('label', 'file-field');
  aLabel.append(document.createTextNode('老师甲离线稿 JSON'));
  const draftAFile = h('input');
  draftAFile.type = 'file';
  draftAFile.id = 'draft-a-file';
  draftAFile.accept = '.json,application/json';
  aLabel.append(draftAFile);
  const bLabel = h('label', 'file-field');
  bLabel.append(document.createTextNode('老师乙离线稿 JSON'));
  const draftBFile = h('input');
  draftBFile.type = 'file';
  draftBFile.id = 'draft-b-file';
  draftBFile.accept = '.json,application/json';
  bLabel.append(draftBFile);
  fileGrid.append(wavLabel, aLabel, bLabel);
  handoffBlock.append(fileGrid);

  const mergeRow = h('div', 'inline');
  const mergeFilesBtn = h('button', 'primary', '校验源样点并合并两份稿子');
  mergeFilesBtn.type = 'button';
  mergeFilesBtn.id = 'merge-files';
  const scenarioCleanBtn = h('button', null, '演练一：甲拆尾段 + 乙改远处音名（可一起接收）');
  scenarioCleanBtn.type = 'button';
  scenarioCleanBtn.id = 'scenario-clean';
  const scenarioConflictBtn = h('button', null, '演练二：乙改的正是甲划出的尾段（冲突裁决）');
  scenarioConflictBtn.type = 'button';
  scenarioConflictBtn.id = 'scenario-conflict';
  mergeRow.append(mergeFilesBtn, scenarioCleanBtn, scenarioConflictBtn);
  handoffBlock.append(mergeRow);

  const downloadRow = h('div', 'inline');
  const dlA = h('button', 'btn-small', '下载演练 · 甲稿');
  dlA.type = 'button';
  dlA.id = 'dl-scenario-a';
  const dlB = h('button', 'btn-small', '下载演练 · 乙稿（远处订正）');
  dlB.type = 'button';
  dlB.id = 'dl-scenario-b';
  const dlCb = h('button', 'btn-small', '下载演练 · 冲突乙稿（尾段订正）');
  dlCb.type = 'button';
  dlCb.id = 'dl-scenario-cb';
  downloadRow.append(dlA, dlB, dlCb);
  handoffBlock.append(downloadRow);

  const mergeOut = h('div', 'merge-out');
  handoffBlock.append(mergeOut);
  root.append(handoffBlock);

  // ---------- 编辑器逻辑 ----------
  const rowRefs = new Map();
  let lane = null;

  function setEditorMsg(text, error = false) {
    editorMsg.textContent = text || '';
    editorMsg.classList.toggle('error', !!error);
  }

  function currentSegmentsPayload() {
    return state.segments.map(s => ({
      id: s.id, label: s.label, start: s.start, end: s.end,
      origin: s.origin ?? 0, kind: s.kind || 'estimate'
    }));
  }

  function renderApprovalTable() {
    rowRefs.clear();
    aBody.replaceChildren();
    const options = noteOptions(24, 96);
    for (const seg of state.segments) {
      const tr = aBody.insertRow();
      if (seg.id === state.selectedId) tr.classList.add('selected-row');

      const tdLabel = tr.insertCell();
      const select = document.createElement('select');
      select.className = 'label-select';
      for (const opt of options) {
        const o = document.createElement('option');
        o.value = opt.value;
        o.textContent = opt.value;
        if (opt.value === seg.label) o.selected = true;
        select.append(o);
      }
      if (!options.some(o => o.value === seg.label)) {
        const o = document.createElement('option');
        o.value = seg.label;
        o.textContent = seg.label;
        o.selected = true;
        select.append(o);
      }
      select.addEventListener('change', () => renameSeg(seg.id, select.value));
      tdLabel.append(select);

      const tdRange = tr.insertCell();
      tdRange.className = 'range-cell';
      tdRange.textContent = `${seg.start.toFixed(3)}–${seg.end.toFixed(3)}`;

      const tdCents = tr.insertCell();
      tdCents.className = 'cents-cell';
      const cached = state.cents.get(seg.id);
      tdCents.textContent = cached ? centsText(cached.cents) : '…';

      const tdFrames = tr.insertCell();
      tdFrames.className = 'frames-cell';
      tdFrames.textContent = cached ? String(cached.frames) : '…';

      const tdEdit = tr.insertCell();
      const splitRowBtn = h('button', 'btn-small', '拆分');
      splitRowBtn.type = 'button';
      splitRowBtn.title = '在该段中点拆成两段';
      splitRowBtn.addEventListener('click', () => splitSeg(seg.id, (seg.start + seg.end) / 2));
      tdEdit.append(splitRowBtn);
      if (seg.origin != null && baseNotes[seg.origin]) {
        const hearEst = h('button', 'btn-small', '听估计');
        hearEst.type = 'button';
        hearEst.title = `试听初始估计区间 ${baseNotes[seg.origin].start.toFixed(2)}–${baseNotes[seg.origin].end.toFixed(2)}s`;
        hearEst.addEventListener('click', event => {
          const n = baseNotes[seg.origin];
          range.playRange(n.start, n.end, event.currentTarget);
        });
        tdEdit.append(hearEst);
      }

      const tdPlay = tr.insertCell();
      const playBtn = h('button', 'play-range', '试听核准范围');
      playBtn.type = 'button';
      playBtn.addEventListener('click', event => range.playRange(seg.start, seg.end, event.currentTarget));
      tdPlay.append(playBtn);

      rowRefs.set(seg.id, { tr, tdRange, tdCents, tdFrames });
    }
  }

  function updateRangeCells() {
    for (const seg of state.segments) {
      const ref = rowRefs.get(seg.id);
      if (ref) ref.tdRange.textContent = `${seg.start.toFixed(3)}–${seg.end.toFixed(3)}`;
    }
  }
  function updateCentsCells() {
    for (const seg of state.segments) {
      const ref = rowRefs.get(seg.id);
      const c = state.cents.get(seg.id);
      if (ref && c) {
        ref.tdCents.textContent = centsText(c.cents);
        ref.tdFrames.textContent = String(c.frames);
      }
    }
  }

  function scheduleEnrich() {
    clearTimeout(state.enrichTimer);
    const seq = ++state.enrichSeq;
    state.enrichTimer = setTimeout(async () => {
      try {
        const data = await post('/api/review/enrich', {
          params, frames, duration, segments: currentSegmentsPayload()
        });
        if (seq !== state.enrichSeq) return;
        state.cents = new Map(data.segments.map(s => [s.id, { cents: s.cents, frames: s.frames }]));
        updateCentsCells();
      } catch (error) {
        report(error.message);
      }
    }, 220);
  }

  function selectSeg(id) {
    state.selectedId = id;
    const seg = state.segments.find(s => s.id === id);
    for (const [sid, ref] of rowRefs) ref.tr.classList.toggle('selected-row', sid === id);
    lane?.update({ selectedId: id });
    if (seg) splitTime.value = ((seg.start + seg.end) / 2).toFixed(3);
  }

  function refreshEditor() {
    state.segments.sort((a, b) => a.start - b.start);
    renderApprovalTable();
    lane?.update({ segments: state.segments, selectedId: state.selectedId });
    scheduleEnrich();
  }

  function splitSeg(id, at) {
    const i = state.segments.findIndex(s => s.id === id);
    if (i < 0) return;
    const seg = state.segments[i];
    let t = at;
    if (snapCheck.checked && grid.length) t = snapTime(t, grid);
    if (t <= seg.start + 0.01 || t >= seg.end - 0.01) {
      setEditorMsg('拆分点必须落在区间内部（远离边界至少 0.01s）。', true);
      return;
    }
    const left = { ...seg, end: t };
    const right = { ...seg, id: `seg-${++state.seq}`, start: t, kind: 'split' };
    state.segments.splice(i, 1, left, right);
    state.ops.push({ kind: 'split', targetBase: seg.origin ?? -1, at: t, leftLabel: seg.label, rightLabel: seg.label });
    state.selectedId = right.id;
    splitTime.value = t.toFixed(3);
    setEditorMsg(`已在 ${t.toFixed(3)}s 拆分出短音「${right.label}」（${(right.end - right.start).toFixed(3)}s）；记得另存核准稿交接。`);
    refreshEditor();
  }

  function renameSeg(id, label) {
    const seg = state.segments.find(s => s.id === id);
    if (!seg || seg.label === label) return;
    state.ops.push({ kind: 'rename', targetBase: seg.origin ?? -1, from: seg.label, label });
    seg.label = label;
    seg.kind = 'rename';
    lane?.update({ segments: state.segments });
    setEditorMsg(`已把该段音名订正为「${label}」，核准音分将按新目标音高重算。`);
    scheduleEnrich();
  }

  function moveEdgeLive(id, edge, t) {
    const i = state.segments.findIndex(s => s.id === id);
    if (i < 0) return;
    const seg = state.segments[i];
    t = Math.max(0, Math.min(duration, t));
    if (edge === 'start') {
      const old = seg.start;
      const prev = state.segments[i - 1];
      const lower = (prev ? prev.start : 0) + 0.03;
      t = Math.max(lower, Math.min(t, seg.end - 0.03));
      seg.start = t;
      if (prev && Math.abs(prev.end - old) < 0.02) prev.end = t;
    } else {
      const old = seg.end;
      const next = state.segments[i + 1];
      const upper = (next ? next.end : duration) - 0.03;
      t = Math.min(upper, Math.max(t, seg.start + 0.03));
      seg.end = t;
      if (next && Math.abs(next.start - old) < 0.02) next.start = t;
    }
    updateRangeCells();
    lane?.update({ segments: state.segments });
    scheduleEnrich();
  }
  function commitMove(id, edge) {
    const seg = state.segments.find(s => s.id === id);
    if (!seg) return;
    state.ops.push({ kind: 'move', targetBase: seg.origin ?? -1, edge, to: seg[edge] });
    setEditorMsg(`边界已移动到 ${seg[edge].toFixed(3)}s。`);
    refreshEditor();
  }

  lane = mountLane(laneHost, {
    segments: state.segments,
    selectedId: state.selectedId,
    frames, grid, duration,
    wav: input.wav,
    editable: true,
    snap: true,
    onSelect: selectSeg,
    onHoverTime: t => { hoverReadout.textContent = `光标 ${t.toFixed(3)}s`; },
    onMoveEdge: moveEdgeLive,
    onMoveEnd: commitMove,
    onSplitAt: splitSeg
  });
  snapCheck.addEventListener('change', () => lane.update({ snap: snapCheck.checked }));
  splitBtn.addEventListener('click', () => {
    const id = state.selectedId || state.segments[0]?.id;
    if (!id) { setEditorMsg('当前没有可拆分的音符区间。', true); return; }
    const t = Number(splitTime.value);
    if (!Number.isFinite(t)) { setEditorMsg('请输入有效的拆分时刻。', true); return; }
    splitSeg(id, t);
  });
  resetBtn.addEventListener('click', () => {
    state.segments = baseNotes.map((n, i) => ({ id: `base-${i}`, label: n.label, start: n.start, end: n.end, origin: i, kind: 'estimate' }));
    state.ops = [];
    state.cents = new Map();
    state.selectedId = null;
    setEditorMsg('已恢复为同一份初始估计，可重新批改。');
    refreshEditor();
  });
  teacherInput.addEventListener('change', () => {
    state.teacher = teacherInput.value.trim();
    try { localStorage.setItem('pitch-rail-teacher', state.teacher); } catch { /* ignore */ }
  });
  saveBtn.addEventListener('click', async () => {
    const teacher = teacherInput.value.trim() || '未署名老师';
    state.teacher = teacher;
    try { localStorage.setItem('pitch-rail-teacher', teacher); } catch { /* ignore */ }
    saveBtn.disabled = true;
    try {
      const draft = await post('/api/review/draft', {
        teacher,
        name: source.name || input.name || '当前源录音.wav',
        pack: { source, params, frames, baseNotes },
        ops: state.ops,
        segments: currentSegmentsPayload()
      });
      const safeTeacher = teacher.replace(/[^\w一-龥-]+/g, '_').slice(0, 20) || 'teacher';
      download(`核准稿-${safeTeacher}-${Date.now()}.json`, JSON.stringify(draft, null, 2));
      setEditorMsg(`已另存可交接核准稿：${draft.segments.length} 个区间，源样点指纹 ${shortFp(draft.source.fingerprint)}。把该 JSON 与源 WAV 交给接手人即可。`);
    } catch (error) {
      setEditorMsg(error.message, true);
      report(error.message);
    } finally {
      saveBtn.disabled = false;
    }
  });

  renderApprovalTable();
  scheduleEnrich();

  // ---------- 合并 / 冲突裁决 ----------
  function renderMerge(mr) {
    mergeOut.replaceChildren();
    const head = h('div', 'merge-head');
    head.append(h('span', 'source-chip',
      `合并依据源样点 ${shortFp(mr.source.fingerprint)} · ${mr.source.rate}Hz · ${(mr.source.duration || 0).toFixed(2)}s`));
    if (mr.conflicts.length) {
      head.append(h('p', 'merge-warning',
        `发现 ${mr.conflicts.length} 段互相排斥的共同受影响原声范围：选定前该段不形成核准值；其余 ${mr.accepted.length} 个已核准区间仍可试听与使用。`));
    } else {
      head.append(h('p', 'merge-ok', `两份稿子的修改已一起接收，最终形成 ${mr.accepted.length} 个核准区间。`));
    }
    mergeOut.append(head);

    const laneHost2 = h('div', 'lane-host merge-lane-host');
    mergeOut.append(laneHost2);
    mountLane(laneHost2, {
      segments: mr.accepted,
      conflicts: mr.conflicts.map(c => ({ start: c.range.start, end: c.range.end, kind: c.kind })),
      frames: mr.frames || frames,
      grid: edgeGrid(mr.frames || frames, (mr.params?.hopMs || 20) / 1000),
      duration: mr.source.duration || duration,
      wav: state.mergeCtx?.wav || input.wav,
      editable: false,
      onAudition: seg => range.playRange(seg.start, seg.end)
    });

    for (const c of mr.conflicts) mergeOut.append(renderConflictCard(c));

    mergeOut.append(h('h4', null, '已成立的核准区间（点击按钮试听其实际核准范围）'));
    mergeOut.append(renderMergeTable(mr.accepted));

    const actions = h('div', 'inline merge-actions');
    const exportFinal = h('button', 'primary', '导出最终核准稿 JSON');
    exportFinal.type = 'button';
    exportFinal.disabled = !mr.ready;
    exportFinal.title = mr.ready ? '导出合并裁决后的完整核准稿' : '还有冲突未裁决，暂不能导出最终稿';
    exportFinal.addEventListener('click', () => {
      const finalDraft = {
        format: DRAFT_FORMAT, version: 1,
        draftId: `final-${Date.now()}`,
        teacher: '双师合并 · 接手核准',
        createdAt: new Date().toISOString(),
        source: mr.source, params: mr.params,
        frames: mr.frames, baseNotes: mr.baseNotes,
        baseHash: '', ops: [], segments: mr.accepted
      };
      download(`最终核准稿-${Date.now()}.json`, JSON.stringify(finalDraft, null, 2));
    });
    const exportCsv = h('button', null, '下载核准音分 CSV');
    exportCsv.type = 'button';
    exportCsv.addEventListener('click', () => {
      const rows = [['label', 'start', 'end', 'cents', 'validFrames', 'status']];
      for (const s of mr.accepted) {
        rows.push([s.label, s.start.toFixed(3), s.end.toFixed(3), s.cents == null ? '' : s.cents.toFixed(2), String(s.frames), s.status || s.kind || 'ok']);
      }
      const csv = rows.map(r => r.map(v => `"${String(v).replace(/"/g, '""')}"`).join(',')).join('\n');
      download(`核准音符-${Date.now()}.csv`, csv, 'text/csv');
    });
    actions.append(exportFinal, exportCsv);
    mergeOut.append(actions);
  }

  function renderConflictCard(c) {
    const card = h('div', 'conflict-card');
    card.append(h('h5', null, `待裁决 ${c.id} · ${kindText(c.kind)}`));
    card.append(h('p', 'conflict-range',
      `共同受影响的原声范围：${c.range.start.toFixed(3)}–${c.range.end.toFixed(3)} 秒（共 ${(c.range.end - c.range.start).toFixed(3)} 秒）`));
    card.append(h('p', 'conflict-msg', c.message));
    const form = h('div', 'conflict-options');
    const radioName = `res-${c.id}-${Math.random().toString(36).slice(2, 7)}`;
    for (const o of c.options) {
      const lab = h('label', 'conflict-option');
      const radio = document.createElement('input');
      radio.type = 'radio';
      radio.name = radioName;
      radio.value = o.choice;
      const who = o.choice === 'a' ? '甲' : '乙';
      const detail = `${who} · ${o.teacher || '老师'}：核准「${o.label}」，范围 ${o.range.start.toFixed(3)}–${o.range.end.toFixed(3)}s，核准音分 ${centsText(o.segment.cents)}（${o.segment.frames} 个有效帧）`;
      lab.append(radio, document.createTextNode(detail));
      form.append(lab);
    }
    const apply = h('button', 'primary btn-small', '应用所选裁决并形成该段核准值');
    apply.type = 'button';
    apply.addEventListener('click', async () => {
      const checked = form.querySelector(`input[name="${radioName}"]:checked`);
      if (!checked) { report('请先选择甲或乙给出的核准值'); return; }
      state.resolutions[c.id] = { conflictId: c.id, choice: checked.value };
      apply.disabled = true;
      try {
        const body = { ...state.mergeCtx, resolutions: Object.values(state.resolutions) };
        const mr = await post('/api/review/merge', body);
        state.merge = mr;
        renderMerge(mr);
        report(`冲突 ${c.id} 已按选择裁决，该段核准值已形成；其他区间保持可用。`);
      } catch (error) {
        apply.disabled = false;
        report(error.message);
      }
    });
    card.append(form, apply);
    return card;
  }

  function renderMergeTable(segs) {
    const wrap = h('div', 'scroll');
    const tableEl = document.createElement('table');
    const thead = tableEl.createTHead().insertRow();
    for (const name of ['核准音名', '实际核准区间 (s)', '核准音分', '有效帧', '归属/状态', '试听实际范围']) {
      const th = h('th', null, name);
      th.scope = 'col';
      thead.append(th);
    }
    const tbody = tableEl.createTBody();
    for (const s of segs) {
      const tr = tbody.insertRow();
      const tdLabel = tr.insertCell();
      const nameStrong = h('strong', null, s.label);
      tdLabel.append(nameStrong);
      if (s.status === 'resolved') tdLabel.append(h('span', 'badge badge-resolved', '已裁决'));
      else if (s.kind === 'merged') tdLabel.append(h('span', 'badge', '双稿合并'));
      const tdRange = tr.insertCell();
      tdRange.className = 'range-cell';
      tdRange.textContent = `${s.start.toFixed(3)}–${s.end.toFixed(3)}`;
      const tdCents = tr.insertCell();
      tdCents.className = 'cents-cell';
      tdCents.textContent = centsText(s.cents);
      if (s.cents == null) tdCents.classList.add('cents-blank');
      tr.insertCell().textContent = String(s.frames);
      tr.insertCell().textContent = s.status === 'resolved' ? '人工裁决' : (s.teacher || '初始估计');
      const tdPlay = tr.insertCell();
      const btn = h('button', 'play-range', '试听核准范围');
      btn.type = 'button';
      btn.addEventListener('click', event => range.playRange(s.start, s.end, event.currentTarget));
      tdPlay.append(btn);
    }
    wrap.append(tableEl);
    return wrap;
  }

  async function loadScenario() {
    if (!state.scenarioCache) state.scenarioCache = await get('/api/review/scenario');
    return state.scenarioCache;
  }
  async function runScenario(which) {
    try {
      const sc = await loadScenario();
      state.resolutions = {};
      if (sc.wav) audio.src = `data:audio/wav;base64,${sc.wav}`;
      const drafts = which === 'conflict' ? [sc.draftA, sc.conflictDraftB] : [sc.draftA, sc.draftB];
      const body = { wav: sc.wav, sourceName: sc.sourceName, drafts };
      state.mergeCtx = body;
      mergeOut.replaceChildren(h('p', 'hint', '正在合并两份离线稿…'));
      const mr = await post('/api/review/merge', body);
      state.merge = mr;
      renderMerge(mr);
    } catch (error) {
      report(error.message);
    }
  }
  scenarioCleanBtn.addEventListener('click', () => runScenario('clean'));
  scenarioConflictBtn.addEventListener('click', () => runScenario('conflict'));

  function downloadScenarioDraft(which) {
    loadScenario().then(sc => {
      const map = {
        a: ['离线稿-老师甲-尾端拆分.json', sc.draftA],
        b: ['离线稿-老师乙-远处订正.json', sc.draftB],
        cb: ['离线稿-老师乙-尾段订正冲突.json', sc.conflictDraftB]
      };
      const [name, draft] = map[which];
      download(name, JSON.stringify(draft, null, 2));
    }).catch(error => report(error.message));
  }
  dlA.addEventListener('click', () => downloadScenarioDraft('a'));
  dlB.addEventListener('click', () => downloadScenarioDraft('b'));
  dlCb.addEventListener('click', () => downloadScenarioDraft('cb'));

  mergeFilesBtn.addEventListener('click', async () => {
    try {
      const af = draftAFile.files[0];
      const bf = draftBFile.files[0];
      if (!af || !bf) throw new Error('请先选择老师甲、老师乙的两份离线稿 JSON 文件');
      const [ta, tb] = await Promise.all([readTextFile(af), readTextFile(bf)]);
      let da;
      let db;
      try {
        da = JSON.parse(ta);
        db = JSON.parse(tb);
      } catch {
        throw new Error('离线稿文件不是合法 JSON');
      }
      if (da.format !== DRAFT_FORMAT || db.format !== DRAFT_FORMAT) {
        throw new Error('所选文件不是本台导出的 pitch-rail 核准稿（format 不符）');
      }
      let wavB64 = input.wav;
      let sourceName = input.name || '';
      const wf = wavFile.files[0];
      if (wf) {
        if (wf.size > 24 * 1024 * 1024) throw new Error('WAV 文件过大（上限约 12 秒 PCM）');
        wavB64 = await fileToBase64(wf);
        sourceName = wf.name;
        audio.src = `data:audio/wav;base64,${wavB64}`;
      }
      state.resolutions = {};
      const body = { wav: wavB64, sourceName, drafts: [da, db] };
      state.mergeCtx = body;
      mergeOut.replaceChildren(h('p', 'hint', '正在按源样点指纹校验并合并…'));
      const mr = await post('/api/review/merge', body);
      state.merge = mr;
      renderMerge(mr);
    } catch (error) {
      mergeOut.replaceChildren(h('p', 'merge-error', error.message));
      report(error.message);
    }
  });
}
