// 轻量浏览器集成冒烟：用 jsdom 载入服务端真实页面 DOM，安装无操作
// Canvas/WebAudio 桩，直接导入真实的 ui/app.js（它会自动跑演示分析），
// 然后驱动交接台按钮走完“完整场景 -> 缺帧 -> 断点 -> 点听 -> 错批/正确
// 恢复”的 UI 接线。不验证真实音频输出（那由 Go/Node 状态机测试覆盖）。
import { createRequire } from 'node:module';

const require = createRequire('/tmp/ui-smoke/package.json');
const { JSDOM } = require('jsdom');

const BASE = process.env.SMOKE_BASE || 'http://127.0.0.1:8177';
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));
let failures = 0;
function check(name, cond, detail = '') {
  if (cond) console.log(`PASS ${name}${detail ? ` — ${detail}` : ''}`);
  else { failures++; console.error(`FAIL ${name} — ${detail}`); }
}
async function waitFor(predicate, timeout = 8000, label = 'condition') {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    try { if (predicate()) return true; } catch { /* 重试 */ }
    await sleep(50);
  }
  console.error(`  等待超时: ${label}`);
  return false;
}

// 相对路径 fetch 指向被测服务。
const realFetch = globalThis.fetch;
globalThis.fetch = (url, opts) => realFetch(typeof url === 'string' && url.startsWith('/') ? BASE + url : url, opts);

// 无操作 2D 上下文代理。
const ctxProxy = new Proxy({}, {
  get: (target, prop) => {
    if (prop === 'canvas') return {};
    if (prop === 'measureText') return () => ({ width: 10 });
    return typeof prop === 'string' ? () => {} : undefined;
  },
  set: () => true,
});

// 最小 WebAudio 桩：缓冲与音源按定时回调 onended。
class FakeBuffer {
  constructor(channels, frames) {
    this.numberOfChannels = channels;
    this.length = frames;
    this.sampleRate = 44100;
    this.data = Array.from({ length: channels }, () => new Float32Array(frames));
  }
  getChannelData(ch) { return this.data[ch]; }
}
class FakeSource {
  constructor(ctx) { this.ctx = ctx; this.buffer = null; this.onended = null; }
  connect() {}
  start() {
    const ms = this.buffer ? Math.max(2, (this.buffer.length / this.buffer.sampleRate) * 1000) : 2;
    setTimeout(() => { const h = this.onended; this.onended = null; h?.(); }, ms);
  }
  stop() { const h = this.onended; this.onended = null; queueMicrotask(() => h?.()); }
}
class FakeAudioContext {
  constructor() { this.currentTime = 0; this.state = 'running'; this.destination = {}; }
  createBuffer(ch, frames) { return new FakeBuffer(ch, frames); }
  createBufferSource() { return new FakeSource(this); }
  async resume() { this.state = 'running'; }
}
globalThis.AudioContext = FakeAudioContext;
globalThis.requestAnimationFrame = cb => setTimeout(() => cb(performance.now()), 16);
globalThis.cancelAnimationFrame = id => clearTimeout(id);

const html = await (await realFetch(BASE + '/')).text();
const dom = new JSDOM(html, { url: BASE + '/', pretendToBeVisual: true });
globalThis.window = dom.window;
globalThis.document = dom.window.document;
dom.window.AudioContext = FakeAudioContext;
dom.window.HTMLCanvasElement.prototype.getContext = () => ctxProxy;
dom.window.HTMLCanvasElement.prototype.getBoundingClientRect = () =>
  ({ left: 0, top: 0, right: 840, bottom: 300, width: 840, height: 300, x: 0, y: 0, toJSON() {} });

// 导入真实入口（顶层会初始化整个页面并自动载入演示）。
await import('../internal/workbench/ui/app.js');

const $ = id => document.getElementById(id);
const text = id => $(id)?.textContent ?? '';

// 1) 初始演示分析跑通，音高曲线画布出现，交接台上下文读取到 WAV 元信息。
await waitFor(() => document.querySelector('#result canvas'), 10000, 'result canvas');
await sleep(300);
check('app.js 初始化并完成演示分析', !!document.querySelector('#result canvas'));
check('发件上下文显示演示 WAV 元信息', text('sender-context').includes('8000 Hz'), text('sender-context'));

// 切到交接页。
$('tab-handover').click();
check('交接视图切换可见', $('view-handover').hidden === false && $('view-analysis').hidden === true);

// 2) 一键完整场景。
$('scenario-complete').click();
await waitFor(() => document.querySelectorAll('#window-cards .window-card').length === 3, 10000, '3 cards');
await sleep(200);
const readyCards = document.querySelectorAll('#window-cards .window-card.status-ready');
check('完整场景三卡均为可复测', readyCards.length === 3, `ready=${readyCards.length}`);
check('卡片显示重算频率 440/440/392',
  document.querySelector('#window-cards').textContent.includes('440.071') &&
  document.querySelector('#window-cards').textContent.includes('392.038'),
  document.querySelector('#window-cards').textContent.replace(/\s+/g, ' ').slice(0, 200));
check('完整场景状态文案 3/3', text('review-status').includes('3/3'), text('review-status'));
check('连续复听按钮可用', $('continuous-play').disabled === false);

// 3) 缺共用帧场景。
$('scenario-missing-shared').click();
await waitFor(() => document.querySelectorAll('#window-cards .status-missing-samples').length === 2, 10000, '2 missing cards');
await sleep(100);
check('缺 54000：两张缺证卡标注位置',
  document.querySelector('#window-cards').textContent.includes('[54000]'),
  document.querySelector('#window-cards').textContent.replace(/\s+/g, ' ').slice(0, 300));
check('第三窗仍可复测且有点听按钮',
  document.querySelectorAll('#window-cards .status-ready').length === 1 &&
  document.querySelector('#window-cards .status-ready button:not([disabled])') !== null);

// 4) 连续复听：前缀播完（桩音频约 18ms）后停在 54000，按钮变为继续。
$('continuous-play').click();
await waitFor(() => text('continuous-play').includes('继续'), 5000, 'continue button after breakpoint');
await sleep(100);
check('连续复听停在断点 54000 且按钮提示从帧 54000 继续',
  text('continuous-play').includes('帧 54000') && text('play-state').includes('54000'),
  `${text('continuous-play')} | ${text('play-state')}`);
check('位置显示原录音时间 1.224 s', text('play-position').includes('1.224'), text('play-position'));

// 5) 单独点听第三窗：结束后连续断点不被挪动。
const auditionBtn = document.querySelector('#window-cards .status-ready button');
auditionBtn.click();
await waitFor(() => text('review-status').includes('单独点听结束'), 5000, 'audition done');
await sleep(50);
check('单独点听第三窗后连续断点仍为 54000',
  text('continuous-play').includes('帧 54000'), text('continuous-play'));

// 6) 用“恢复件文件”路径给错批恢复件：UI 拒绝且连续断点保持。
const scenario = await (await globalThis.fetch(BASE + '/api/handover/scenario')).json();
const recoveryInput = $('recovery-file');
function chooseRecoveryFile(recovery) {
  const file = new File([JSON.stringify(recovery)], 'pitch-recovery.json', { type: 'application/json' });
  Object.defineProperty(recoveryInput, 'files', { configurable: true, value: [file] });
  recoveryInput.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
}
chooseRecoveryFile(scenario.recoveryWrong);
await waitFor(() => text('review-status').includes('错批恢复件已拒绝'), 10000, 'wrong file rejected');
await sleep(100);
check('错批文件被拒后连续断点仍为 54000（未被重载/挪动）',
  text('continuous-play').includes('帧 54000'), text('continuous-play'));

// 7) 给正确恢复件文件：证据更新、三卡恢复，但播放器不自动续播，按钮仍指向 54000。
chooseRecoveryFile(scenario.recoveryShared);
await waitFor(() => document.querySelectorAll('#window-cards .status-ready').length === 3, 10000, '3 ready after file recovery');
await waitFor(() => text('review-status').includes('恢复件已应用'), 5000, 'recovery applied status');
await sleep(100);
check('正确恢复后三窗卡片恢复', document.querySelectorAll('#window-cards .status-ready').length === 3);
check('补件只更新证据：仍停在 54000，等待接手人点继续',
  text('continuous-play').includes('从帧 54000 起') && text('review-status').includes('请手动点“继续”'),
  `${text('continuous-play')} | ${text('review-status').slice(0, 120)}`);

// 8) 点继续：从刚恢复的 54000 起，播完剩余重叠段与第三窗，本轮完成。
$('continuous-play').click();
await waitFor(() => text('continuous-play').includes('重新开始一轮'), 8000, 'round finished after resume');
await sleep(100);
check('继续后整轮完成（第三窗在本轮出现一次）', text('play-state').includes('连续复听完成'), text('play-state'));
check('结束位置为第三窗末尾原录音时间 6.865 s', text('play-position').includes('6.865'), text('play-position'));

// 8) 发件台载入核对场景录音（走真实 /api/run 立体声分析）并预填三窗。
$('sender-scenario').click();
await waitFor(() => text('sender-status').includes('核对场景已载入'), 15000, 'sender scenario loaded');
await sleep(300);
check('发件台选中帧 71/72/401 与区间 53228',
  text('selected-windows').includes('第 71 帧') &&
  text('selected-windows').includes('第 72 帧') &&
  text('selected-windows').includes('第 401 帧') &&
  text('selected-windows').includes('[53228, 55346)'),
  text('selected-windows').replace(/\s+/g, ' ').slice(0, 300));
check('发件上下文识别 44100 Hz 双声道', text('sender-context').includes('44100 Hz / 2 声道'), text('sender-context'));

// 9) 中心时间加窗（当前设置已是 17ms）。
$('pick-center').value = '6.841';
$('add-center').click();
await sleep(100);
check('按中心 6.841 加窗吸附到第 401 帧（去重）',
  (text('selected-windows').match(/第 401 帧/g) || []).length === 1,
  text('selected-windows').replace(/\s+/g, ' ').slice(0, 300));

console.log(failures ? `\nUI 冒烟 ${failures} 项失败` : '\nUI DOM 冒烟全部通过');
process.exit(failures ? 1 : 0);
