import { download } from './download.js';
import { buildHandover, buildRecovery, reviewHandover, applyRecovery, fetchScenario } from './handover_api.js';
import { ReviewPlayer } from './review_player.js';
import {
  resolveFrameIndex,
  frameCenterTime,
  windowSourceRange,
  formatOriginalTime,
  parsePositionList,
} from './play_plan.js';
import { readWavMeta } from './pcm_codec.js';
import { drawListenTrack, drawSelectionMarks, frameIndexFromPointer } from './track_view.js';

const NOTE_NAMES = ['C', 'C♯', 'D', 'D♯', 'E', 'F', 'F♯', 'G', 'G♯', 'A', 'A♯', 'B'];
function noteName(midi) {
  if (midi == null) return '—';
  return `${NOTE_NAMES[midi % 12]}${Math.floor(midi / 12) - 1}`;
}

function setStatus(element, text, error = false) {
  element.textContent = text;
  element.classList.toggle('error', Boolean(error));
}

async function readFileJSON(file) {
  const text = await file.text();
  return JSON.parse(text);
}

export function initHandover({ readInput, loadInput }) {
  const byId = id => document.getElementById(id);

  // ---------- 视图切换 ----------
  const tabAnalysis = byId('tab-analysis');
  const tabHandover = byId('tab-handover');
  const viewAnalysis = byId('view-analysis');
  const viewHandover = byId('view-handover');
  function showTab(which) {
    const analysis = which === 'analysis';
    viewAnalysis.hidden = !analysis;
    viewHandover.hidden = analysis;
    tabAnalysis.classList.toggle('active', analysis);
    tabHandover.classList.toggle('active', !analysis);
    tabAnalysis.setAttribute('aria-selected', String(analysis));
    tabHandover.setAttribute('aria-selected', String(!analysis));
    if (!analysis) refreshTrack();
  }
  tabAnalysis.addEventListener('click', () => showTab('analysis'));
  tabHandover.addEventListener('click', () => showTab('handover'));

  // ---------- 发件台状态 ----------
  const senderStatus = byId('sender-status');
  const senderContext = byId('sender-context');
  const selectedBox = byId('selected-windows');
  const baselineBox = byId('sender-baseline');
  const pickCenter = byId('pick-center');
  const pickMode = byId('pick-mode');
  const recoveryPositions = byId('recovery-positions');

  const sender = {
    selected: new Map(), // frameIndex -> { fi }
    frames: null,
    input: null,
    built: null,
    scenario: null,
  };

  function currentSettings() {
    try {
      const input = readInput();
      return {
        input,
        hopMs: Number(input.hopMs) || 20,
        rate: null,
        channels: null,
      };
    } catch {
      return { input: null, hopMs: 20, rate: null, channels: null };
    }
  }

  function wavMetaOf(input) {
    try {
      return input?.wav ? readWavMeta(input.wav) : null;
    } catch {
      return null;
    }
  }

  function refreshSenderContext() {
    const { input, hopMs } = currentSettings();
    if (!input) {
      senderContext.textContent = '当前高级 JSON 无法解析';
      return;
    }
    const meta = wavMetaOf(input);
    const wavInfo = meta
      ? `WAV ${meta.rate} Hz / ${meta.channels} 声道 / PCM16${meta.frames ? ` / ${meta.frames} 帧` : ''}`
      : input.wav ? 'WAV 已载入（头部格式待生成时校验）' : '尚未载入 WAV';
    senderContext.textContent =
      `当次设置：A4=${input.a4 ?? '—'}，搜索 ${input.low ?? '—'}–${input.high ?? '—'} Hz，` +
      `可信度 ≥ ${input.threshold ?? '—'}，帧间隔 ${hopMs} ms；${wavInfo}`;
  }

  function renderSelected() {
    const { hopMs } = currentSettings();
    const meta = wavMetaOf(currentSettings().input);
    const rate = meta?.rate ?? 44100;
    const items = [...sender.selected.values()].sort((a, b) => a.fi - b.fi);
    selectedBox.replaceChildren();
    if (!items.length) {
      const p = document.createElement('p');
      p.className = 'hint';
      p.textContent = '还没有选窗。输入中心秒数添加，或开启点选模式后在音高曲线上点击帧。';
      selectedBox.append(p);
    }
    items.forEach((item, order) => {
      const center = frameCenterTime(item.fi, hopMs);
      const [start, end] = windowSourceRange(rate, hopMs, item.fi);
      const row = document.createElement('div');
      row.className = 'selected-row';
      const info = document.createElement('div');
      info.className = 'selected-info';
      info.textContent = `窗 ${order + 1} · 第 ${item.fi} 帧 · 中心 ${center.toFixed(3)} s · 必需源帧 [${start}, ${end})`;
      const remove = document.createElement('button');
      remove.type = 'button';
      remove.textContent = '移除';
      remove.addEventListener('click', () => {
        sender.selected.delete(item.fi);
        renderSelected();
        redrawSelectionMarks();
      });
      row.append(info, remove);
      selectedBox.append(row);
    });
    redrawSelectionMarks();
  }

  function redrawSelectionMarks() {
    const canvas = document.querySelector('#result canvas');
    if (canvas && sender.frames) {
      drawSelectionMarks(canvas, sender.frames, [...sender.selected.keys()]);
    }
  }

  function attachTracePicker() {
    const canvas = document.querySelector('#result canvas');
    if (!canvas || canvas.dataset.pickerBound === '1') return;
    canvas.dataset.pickerBound = '1';
    canvas.addEventListener('click', event => {
      if (!pickMode.checked || !sender.frames) return;
      const fi = frameIndexFromPointer(canvas, event, sender.frames);
      if (fi < 0) return;
      if (sender.selected.has(fi)) sender.selected.delete(fi);
      else sender.selected.set(fi, { fi });
      renderSelected();
    });
  }

  // 由 app.js 在每次分析成功后调用。
  function noteAnalysis(data, input) {
    sender.frames = data.frames;
    sender.input = input;
    refreshSenderContext();
    attachTracePicker();
    renderSelected();
  }

  byId('add-center').addEventListener('click', () => {
    const center = Number(pickCenter.value);
    if (!Number.isFinite(center) || center <= 0) {
      setStatus(senderStatus, '请输入有效的中心时间（秒）', true);
      return;
    }
    const { hopMs } = currentSettings();
    const fi = resolveFrameIndex(center, hopMs);
    if (sender.frames && fi >= sender.frames.length) {
      setStatus(senderStatus, `吸附到第 ${fi} 帧，超出本次分析帧数 ${sender.frames.length}`, true);
      return;
    }
    sender.selected.set(fi, { fi });
    pickCenter.value = '';
    renderSelected();
    setStatus(senderStatus, `已添加：中心 ${frameCenterTime(fi, hopMs).toFixed(3)} s = 第 ${fi} 帧（${hopMs} ms 网格）`);
  });

  byId('fill-shared').addEventListener('click', () => {
    const { hopMs } = currentSettings();
    const meta = wavMetaOf(currentSettings().input);
    const rate = meta?.rate ?? 44100;
    const ranges = [...sender.selected.keys()]
      .map(fi => windowSourceRange(rate, hopMs, fi))
      .sort((a, b) => a[0] - b[0]);
    if (ranges.length < 2) {
      setStatus(senderStatus, '至少选择两个窗才能求共用帧区间', true);
      return;
    }
    // 两两交集再合并，得到被两个或更多窗共用的位置区间。
    const overlaps = [];
    for (let i = 0; i < ranges.length; i++) {
      for (let j = i + 1; j < ranges.length; j++) {
        const start = Math.max(ranges[i][0], ranges[j][0]);
        const end = Math.min(ranges[i][1], ranges[j][1]);
        if (start < end) overlaps.push([start, end]);
      }
    }
    if (!overlaps.length) {
      setStatus(senderStatus, '所选窗的必需样本区间没有重叠', true);
      return;
    }
    const merged = [];
    for (const [s, e] of overlaps.sort((a, b) => a[0] - b[0])) {
      const cur = merged[merged.length - 1];
      if (cur && s <= cur[1]) cur[1] = Math.max(cur[1], e);
      else merged.push([s, e]);
    }
    recoveryPositions.value = merged.map(([s, e]) => `${s}..${e - 1}`).join(', ');
    setStatus(senderStatus, `已填入 ${merged.length} 段多窗共用帧区间，可另存为恢复件`);
  });

  byId('build-main').addEventListener('click', async () => {
    try {
      const { input } = currentSettings();
      if (!input?.wav) throw new Error('请先在音高分析台载入 WAV 并运行');
      if (!sender.selected.size) throw new Error('请先添加或点选至少一个窗');
      const selections = [...sender.selected.values()].sort((a, b) => a.fi - b.fi).map(s => ({ frameIndex: s.fi }));
      setStatus(senderStatus, '正在生成交接主件并实算参照值…');
      const data = await buildHandover({
        wav: input.wav,
        a4: Number(input.a4),
        low: Number(input.low),
        high: Number(input.high),
        threshold: Number(input.threshold),
        hopMs: Number(input.hopMs),
        selections,
      });
      sender.built = data.handover;
      download('pitch-handover-main.json', JSON.stringify(data.handover, null, 2));
      renderBaseline(data.windows);
      const sampleFrames = data.handover.segments.reduce((n, seg) => {
        const bytes = Math.floor((seg.pcm.length * 3) / 4); // base64 近似
        return n + Math.floor(bytes / (2 * data.handover.source.channels));
      }, 0);
      setStatus(senderStatus,
        `主件已下载：批次 ${data.handover.batchId}；${data.handover.windows.length} 个窗、` +
        `${data.handover.segments.length} 段原样本（约 ${sampleFrames} 帧）。可在下方填写位置另存恢复件。`);
    } catch (error) {
      setStatus(senderStatus, error.message, true);
    }
  });

  function renderBaseline(windows) {
    baselineBox.replaceChildren();
    const title = document.createElement('h3');
    title.textContent = '发件方整份源录音参照值（不会写入主件）';
    const wrap = document.createElement('div');
    wrap.className = 'scroll';
    const table = document.createElement('table');
    const head = table.createTHead().insertRow();
    for (const label of ['窗', '帧', '中心 s', '有声', '频率 Hz', '音名', '音分', '置信']) {
      const cell = document.createElement('th');
      cell.textContent = label;
      head.append(cell);
    }
    const body = table.createTBody();
    windows.forEach((item, i) => {
      const r = item.result;
      const row = body.insertRow();
      const cells = [
        `窗 ${i + 1}`, item.spec.frameIndex, item.spec.center.toFixed(3),
        r.hz != null ? '有声' : '无声',
        r.hz != null ? r.hz.toFixed(2) : '—',
        r.midi != null ? noteName(r.midi) : '—',
        r.cents != null ? r.cents.toFixed(1) : '—',
        r.confidence.toFixed(3),
      ];
      cells.forEach(v => row.insertCell().textContent = String(v));
    });
    wrap.append(table);
    baselineBox.append(title, wrap);
  }

  byId('export-recovery').addEventListener('click', async () => {
    try {
      if (!sender.built) throw new Error('请先生成交接主件（恢复件需要同批批次号）');
      const positions = parsePositionList(recoveryPositions.value);
      if (!positions.length) throw new Error('请填写至少一个恢复帧位置');
      const { input } = currentSettings();
      setStatus(senderStatus, `正在抽取 ${positions.length} 个源帧生成恢复件…`);
      const recovery = await buildRecovery({ wav: input.wav, batchId: sender.built.batchId, positions });
      download('pitch-recovery.json', JSON.stringify(recovery, null, 2));
      setStatus(senderStatus, `恢复件已下载：含帧 ${positions.join(', ')} 的全部 ${sender.built.source.channels} 声道原值`);
    } catch (error) {
      setStatus(senderStatus, error.message, true);
    }
  });

  byId('sender-scenario').addEventListener('click', async () => {
    try {
      setStatus(senderStatus, '正在载入 44.1 kHz 核对场景录音…');
      const scenario = await getScenario();
      sender.scenario = scenario;
      await loadInput({
        wav: scenario.wav,
        a4: scenario.settings.a4,
        low: scenario.settings.low,
        high: scenario.settings.high,
        threshold: scenario.settings.threshold,
        hopMs: scenario.settings.hopMs,
      });
      sender.selected = new Map(scenario.frameIndices.map(fi => [fi, { fi }]));
      refreshSenderContext();
      renderSelected();
      setStatus(senderStatus, '核对场景已载入：已选中心 1.231 / 1.248 / 6.841 s（帧 71/72/401，17 ms）');
      showTab('handover');
    } catch (error) {
      setStatus(senderStatus, error.message, true);
    }
  });

  // ---------- 接手复测台状态 ----------
  const reviewStatus = byId('review-status');
  const cardsBox = byId('window-cards');
  const playButton = byId('continuous-play');
  const playState = byId('play-state');
  const playPosition = byId('play-position');
  const trackCanvas = byId('listen-track');
  const mainFile = byId('main-file');
  const recoveryFile = byId('recovery-file');

  const receiver = { handover: null, review: null, recovery: null, scenario: null, player: null };

  receiver.player = new ReviewPlayer({
    onPosition: ({ position, rate }) => {
      playPosition.textContent = `原录音时间 ${formatOriginalTime(position, rate)} · 第 ${Math.round(position)} 帧`;
      refreshTrack(position);
    },
    onState: () => syncPlayUI(),
  });

  function refreshTrack(cursorOverride) {
    if (!receiver.handover || !receiver.review) return;
    const player = receiver.player;
    drawListenTrack(trackCanvas, {
      rate: receiver.handover.source.rate,
      frameCount: receiver.handover.source.frames,
      review: receiver.review,
      cursor: cursorOverride ?? player.cursor,
      breakpoint: player.stopAt,
    });
  }

  function syncPlayUI() {
    if (!receiver.review) {
      playButton.disabled = true;
      playButton.textContent = '开始连续复听';
      playState.textContent = '未载入主件';
      return;
    }
    const phase = receiver.player.phase;
    playButton.disabled = phase === 'playing';
    if (phase === 'idle') {
      playButton.textContent = '开始连续复听';
      playState.textContent = `从最早所选窗起点（帧 ${receiver.review.plan.earliestStart}）开始，只听选中原声`;
    } else if (phase === 'playing') {
      playButton.textContent = '复听中…';
      playState.textContent = '连续复听中（原采样率 / 原声道）';
    } else if (phase === 'stopped') {
      const bp = receiver.player.stopAt ?? receiver.review.plan.breakpoint;
      const rate = receiver.handover.source.rate;
      playButton.textContent = bp != null ? `继续连续复听（从帧 ${bp} 起）` : '继续连续复听';
      playState.textContent = bp != null
        ? `已停在断点：第 ${bp} 帧（原录音 ${formatOriginalTime(bp, rate)}）之前；补件后由你点继续`
        : '已停止';
    } else if (phase === 'finished') {
      playButton.textContent = '重新开始一轮';
      playState.textContent = '本轮连续复听完成：所选原声（重叠只听一次）已全部听完';
    }
    refreshTrack();
  }

  function renderCards() {
    cardsBox.replaceChildren();
    const rate = receiver.handover.source.rate;
    receiver.review.windows.forEach((win, i) => {
      const card = document.createElement('article');
      card.className = `window-card status-${win.status}`;
      const head = document.createElement('div');
      head.className = 'card-head';
      const title = document.createElement('h3');
      title.textContent = `窗 ${i + 1} · 第 ${win.frameIndex} 帧 · 中心 ${win.center.toFixed(3)} s`;
      const badge = document.createElement('span');
      badge.className = `badge badge-${win.status}`;
      badge.textContent = win.status === 'ready' ? '可复测' : win.status === 'missing-samples' ? '缺必需样本' : '缺当次设置';
      head.append(title, badge);
      card.append(head);

      const meta = document.createElement('p');
      meta.className = 'meta';
      meta.textContent = `原时间位置 ${formatOriginalTime(win.start, rate)} – ${formatOriginalTime(win.end, rate)}` +
        `（零基源帧 [${win.start}, ${win.end})，${receiver.handover.source.channels} 声道 / ${rate} Hz）`;
      card.append(meta);

      if (win.status === 'ready' && win.result) {
        const r = win.result;
        const result = document.createElement('div');
        result.className = 'result-grid';
        const voiced = r.hz != null;
        result.appendChild(metric('有声判定', voiced ? '有声' : '无声', voiced ? 'ok' : 'muted'));
        result.appendChild(metric('频率', r.hz != null ? `${r.hz.toFixed(3)} Hz` : '—'));
        result.appendChild(metric('音名', r.midi != null ? noteName(r.midi) : '—'));
        result.appendChild(metric('音分偏差', r.cents != null ? `${r.cents.toFixed(2)} cents` : '—'));
        result.appendChild(metric('置信度', r.confidence.toFixed(4)));
        card.append(result);
      } else {
        const reason = document.createElement('p');
        reason.className = 'missing-reason';
        if (win.status === 'missing-samples') {
          const shown = win.missing.slice(0, 16).join(', ');
          reason.textContent = `证据不足：${win.reason}。缺失位置：[${shown}${win.missing.length > 16 ? ` … 共 ${win.missing.length} 帧` : ''}]`;
        } else {
          reason.textContent = `证据不足：${win.reason}`;
        }
        card.append(reason);
      }

      const actions = document.createElement('div');
      actions.className = 'card-actions';
      const audition = document.createElement('button');
      audition.type = 'button';
      audition.textContent = '单独点听此窗（到窗末即停）';
      audition.disabled = win.status !== 'ready';
      audition.addEventListener('click', async () => {
        audition.disabled = true;
        setStatus(reviewStatus, `正在单独点听窗 ${i + 1}（不影响连续复听断点）…`);
        try {
          await receiver.player.auditionWindow(win);
          setStatus(reviewStatus, `窗 ${i + 1} 单独点听结束；连续复听断点保持在第 ${receiver.player.stopAt ?? receiver.player.cursor} 帧`);
        } catch (error) {
          setStatus(reviewStatus, error.message, true);
        } finally {
          audition.disabled = false;
        }
      });
      actions.append(audition);
      card.append(actions);
      cardsBox.append(card);
    });
  }

  function metric(label, value, tone = '') {
    const box = document.createElement('div');
    box.className = `metric ${tone}`;
    const k = document.createElement('span');
    k.className = 'metric-k';
    k.textContent = label;
    const v = document.createElement('span');
    v.className = 'metric-v';
    v.textContent = value;
    box.append(k, v);
    return box;
  }

  async function loadMainObject(handover) {
    if (!handover || handover.format !== 'pitch-rail-handover') {
      throw new Error('文件不是 pitch-rail 交接主件（format=pitch-rail-handover）');
    }
    setStatus(reviewStatus, '正在只凭主件重算所选窗…');
    const review = await reviewHandover(handover);
    receiver.handover = handover;
    receiver.review = review;
    receiver.recovery = null;
    receiver.player.setBundle(handover, review, { fresh: true });
    renderCards();
    syncPlayUI();
    drawListenTrack(trackCanvas, {
      rate: handover.source.rate,
      frameCount: handover.source.frames,
      review,
      cursor: review.plan.earliestStart,
      breakpoint: review.plan.breakpoint,
    });
    const affected = review.windows.filter(w => w.status !== 'ready').length;
    setStatus(reviewStatus,
      `主件已载入（批次 ${handover.batchId}）：${review.readyCount}/${review.windows.length} 窗可复测` +
      (affected ? `，${affected} 个窗证据/设置不足已标出` : '，全部窗已实际重算'));
  }

  async function applyRecoveryObject(recovery) {
    if (!receiver.handover) throw new Error('请先载入交接主件');
    setStatus(reviewStatus, '正在校验并应用恢复件…');
    try {
      const data = await applyRecovery(receiver.handover, recovery);
      receiver.handover = data.handover;
      receiver.review = data.review;
      receiver.recovery = null;
      receiver.player.setBundle(data.handover, data.review, { fresh: false });
      renderCards();
      syncPlayUI();
      const positions = (data.report?.applied ?? []).join(', ');
      const stillMissing = data.review.windows.filter(w => w.status !== 'ready').length;
      setStatus(reviewStatus,
        `恢复件已应用，补回帧 [${positions}] 的全部声道原值；证据状态已更新。` +
        (stillMissing ? `仍有 ${stillMissing} 个窗缺证。连续复听请手动点“继续”。` : '全部窗恢复可复测。连续复听请手动点“继续”。'));
    } catch (error) {
      if (error.code === 'batch-mismatch') {
        setStatus(reviewStatus, `错批恢复件已拒绝：${error.message} 主件与恢复件不是同一批录音/内容；前两窗仍缺证，连续复听仍停在同一断点。`, true);
      } else {
        setStatus(reviewStatus, `恢复件应用失败：${error.message}`, true);
      }
    }
  }

  async function getScenario() {
    if (!receiver.scenario) receiver.scenario = await fetchScenario();
    return receiver.scenario;
  }

  mainFile.addEventListener('change', async () => {
    const file = mainFile.files[0];
    if (!file) return;
    try {
      const handover = await readFileJSON(file);
      await loadMainObject(handover);
    } catch (error) {
      setStatus(reviewStatus, `主件载入失败：${error.message}`, true);
    } finally {
      mainFile.value = '';
    }
  });

  recoveryFile.addEventListener('change', async () => {
    const file = recoveryFile.files[0];
    if (!file) return;
    try {
      const recovery = await readFileJSON(file);
      receiver.recovery = recovery;
      if (receiver.handover) await applyRecoveryObject(recovery);
      else setStatus(reviewStatus, '恢复件已选择，请先载入主件再应用', true);
    } catch (error) {
      setStatus(reviewStatus, `恢复件读取失败：${error.message}`, true);
    } finally {
      recoveryFile.value = '';
    }
  });

  byId('load-main-btn').addEventListener('click', () => mainFile.click());
  byId('apply-rec-btn').addEventListener('click', async () => {
    try {
      if (receiver.recovery) await applyRecoveryObject(receiver.recovery);
      else if (recoveryFile.files[0]) {
        await applyRecoveryObject(await readFileJSON(recoveryFile.files[0]));
      } else {
        setStatus(reviewStatus, '请先选择恢复件 JSON 文件', true);
      }
    } catch (error) {
      setStatus(reviewStatus, error.message, true);
    }
  });

  playButton.addEventListener('click', () => {
    if (!receiver.review) return;
    if (receiver.player.phase === 'stopped') receiver.player.resume();
    else receiver.player.startRound();
  });

  async function scenarioStep(kind) {
    try {
      const scenario = await getScenario();
      if (kind === 'complete') await loadMainObject(scenario.mainComplete);
      else if (kind === 'missing-shared') await loadMainObject(scenario.mainMissingShared);
      else if (kind === 'missing-exclusive') await loadMainObject(scenario.mainMissingExclusive);
      else if (kind === 'wrong-rec') {
        await loadMainObject(scenario.mainMissingShared);
        await applyRecoveryObject(scenario.recoveryWrong);
      } else if (kind === 'correct-rec') {
        await loadMainObject(scenario.mainMissingShared);
        await applyRecoveryObject(scenario.recoveryShared);
      }
    } catch (error) {
      setStatus(reviewStatus, `场景操作失败：${error.message}`, true);
    }
  }
  byId('scenario-complete').addEventListener('click', () => scenarioStep('complete'));
  byId('scenario-missing-shared').addEventListener('click', () => scenarioStep('missing-shared'));
  byId('scenario-missing-exclusive').addEventListener('click', () => scenarioStep('missing-exclusive'));
  byId('scenario-wrong-rec').addEventListener('click', () => scenarioStep('wrong-rec'));
  byId('scenario-correct-rec').addEventListener('click', () => scenarioStep('correct-rec'));

  refreshSenderContext();
  syncPlayUI();

  return { noteAnalysis };
}
