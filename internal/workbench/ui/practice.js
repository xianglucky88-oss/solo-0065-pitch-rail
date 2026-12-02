import { liveApi, pcm16ToBase64 } from './live-api.js';
import { parseWav } from './wav-codec.js';
import { renderLive, renderLiveTable, renderCounters, renderFinal } from './live-view.js';

export function mountPractice(readConfig, setStatus) {
  const startBtn = document.getElementById('mic-start');
  const stopBtn = document.getElementById('mic-stop');
  const simToggle = document.getElementById('sim-toggle');
  const simControls = document.getElementById('sim-controls');
  const livePanel = document.getElementById('live-panel');
  const finalPanel = document.getElementById('final-panel');
  const canvas = document.getElementById('live-canvas');
  const tableBody = document.querySelector('#live-table tbody');
  const counters = document.getElementById('live-counters');

  let simulator = false;
  let session = null;
  let pollTimer = null;
  let audioCtx = null;
  let micStream = null;
  let processor = null;
  let sourceNode = null;
  let simTimers = [];

  simToggle.addEventListener('click', () => {
    simulator = !simulator;
    simToggle.textContent = `演练模式：${simulator ? '开' : '关'}`;
    simControls.hidden = !simulator;
  });

  startBtn.addEventListener('click', () => {
    const runner = simulator ? runSimulator : runMicrophone;
    runner().catch(error => {
      setStatus(error.message || String(error));
      teardownMic();
      clearSimTimers();
      session = null;
      setBusy(false);
      livePanel.hidden = true;
    });
  });
  stopBtn.addEventListener('click', () => stop(true));

  function setBusy(busy) {
    startBtn.disabled = busy;
    stopBtn.disabled = !busy;
  }

  async function openSession(rate) {
    // 实时入口只需要分析参数，不携带离线 WAV（可能很大）。
    const { a4, low, high, threshold, hopMs } = readConfig();
    const { id } = await liveApi.start({ a4, low, high, threshold, hopMs }, rate);
    session = { id, rate };
    livePanel.hidden = false;
    finalPanel.hidden = true;
    setBusy(true);
    setStatus('练习已开始，位置按设备样点标记。');
  }

  function schedulePolling() {
    clearInterval(pollTimer);
    pollTimer = setInterval(refresh, 120);
  }

  async function refresh() {
    if (!session) return;
    try {
      const snap = await liveApi.snapshot(session.id);
      renderCounters(counters, snap);
      renderLive(canvas, snap);
      renderLiveTable(tableBody, snap);
    } catch (error) {
      setStatus(error.message || String(error));
    }
  }

  // ---- 真实话筒：连续供帧，分片按 AudioContext 设备采样率的样点编号 ----
  async function runMicrophone() {
    micStream = await navigator.mediaDevices.getUserMedia({
      audio: { channelCount: 1, echoCancellation: false, noiseSuppression: false, autoGainControl: false }
    });
    audioCtx = new AudioContext();
    await audioCtx.audioWorklet.addModule('/recorder-worklet.js');
    const rate = audioCtx.sampleRate;
    await openSession(rate);
    sourceNode = audioCtx.createMediaStreamSource(micStream);
    processor = new AudioWorkletNode(audioCtx, 'pitch-recorder', {
      outputChannelCount: [1],
      processorOptions: { frameSamples: Math.max(128, Math.round(rate * 0.02)) }
    });
    let nextSample = 0;
    processor.port.onmessage = event => {
      if (!session) return;
      const samples = event.data.samples;
      const first = nextSample;
      nextSample += samples.length;
      liveApi
        .chunk(session.id, first, pcm16ToBase64(samples))
        .then(refresh)
        .catch(error => setStatus(error.message || String(error)));
    };
    sourceNode.connect(processor);
    // 经零增益节点连到终点：保证 worklet 持续被拉取处理，又不回放话筒声。
    const silentSink = audioCtx.createGain();
    silentSink.gain.value = 0;
    processor.connect(silentSink);
    silentSink.connect(audioCtx.destination);
    schedulePolling();
  }

  async function teardownMic() {
    clearInterval(pollTimer);
    if (processor) {
      try {
        processor.disconnect();
      } catch {}
      processor = null;
    }
    if (sourceNode) {
      try {
        sourceNode.disconnect();
      } catch {}
      sourceNode = null;
    }
    if (micStream) {
      micStream.getTracks().forEach(t => t.stop());
      micStream = null;
    }
    if (audioCtx) {
      await audioCtx.close().catch(() => {});
      audioCtx = null;
    }
  }

  // ---- 演练模式：同一份校样分不等批次，一批迟到，一段明确标失 ----
  async function runSimulator() {
    const file = document.getElementById('sim-wav').files[0];
    if (!file) throw new Error('演练模式请先选择校样 WAV');
    const bytes = new Uint8Array(await file.arrayBuffer());
    const { rate, samples } = parseWav(bytes);
    await openSession(rate);

    const lateIndex = Math.max(0, Number(document.getElementById('sim-late').value) || 0);
    const lateDelay = Math.max(0, Number(document.getElementById('sim-late-ms').value) || 0);
    const lossStartMs = Number(document.getElementById('sim-loss-start').value) || 0;
    const lossEndMs = Number(document.getElementById('sim-loss-end').value) || 0;
    const lossStart = Math.round((lossStartMs / 1000) * rate);
    const lossEnd = Math.round((lossEndMs / 1000) * rate);

    // 不等长批次：以不同块长切分校样。
    const sizes = [320, 640, 480, 1000, 560, 900, 400, 1200];
    const batches = [];
    let at = 0;
    let k = 0;
    while (at < samples.length) {
      const size = sizes[k % sizes.length];
      const end = Math.min(at + size, samples.length);
      batches.push({ first: at, samples: samples.slice(at, end) });
      at = end;
      k++;
    }
    const lateBatch = batches[Math.min(lateIndex, batches.length - 1)];

    // 明确标出丢失源帧范围（若与批次相交，发送时跳过这些样点）。
    if (lossEnd > lossStart) {
      await liveApi.loss(session.id, [{ start: lossStart, end: lossEnd }]);
    }

    const sendBatch = async batch => {
      // 把与失采区间重叠的样点剔掉，保持设备样点编号不变。
      const pieces = [];
      const push = (a, b) => {
        if (b > a) pieces.push({ first: a, samples: batch.samples.subarray(a - batch.first, b - batch.first) });
      };
      if (lossEnd > lossStart) {
        push(cursor, Math.min(batch.first + batch.samples.length, lossStart));
        push(Math.max(batch.first, lossEnd), batch.first + batch.samples.length);
      } else {
        push(batch.first, batch.first + batch.samples.length);
      }
      for (const piece of pieces) {
        if (piece.samples.length === 0) continue;
        await liveApi.chunk(session.id, piece.first, pcm16ToBase64(piece.samples));
      }
      await refresh();
    };

    setStatus(`校样分 ${batches.length} 批，第 ${batches.indexOf(lateBatch)} 批迟到 ${lateDelay} ms。`);
    for (let i = 0; i < batches.length; i++) {
      if (batches[i] === lateBatch) continue;
      simTimers.push(setTimeout(() => sendBatch(batches[i]).catch(setStatus), i * 90));
    }
    simTimers.push(
      setTimeout(() => {
        setStatus('等待迟到批：证据不足的位置显示待定，已确认部分保持不动。');
        sendBatch(lateBatch)
          .then(() => setStatus('迟到批已补齐，待定位置被确认，已确认位置未挪动。'))
          .catch(setStatus);
      }, 90 * batches.length + lateDelay)
    );
    schedulePolling();
  }

  function clearSimTimers() {
    for (const t of simTimers) clearTimeout(t);
    simTimers = [];
  }

  async function stop(userStopped) {
    if (!session) return;
    clearInterval(pollTimer);
    clearSimTimers();
    const id = session.id;
    try {
      if (userStopped) setStatus('停录中，正在用实际采到的声音生成最终结果…');
      const final = await liveApi.finish(id);
      renderFinal(finalPanel, final);
      finalPanel.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
      setStatus(`练习结束：${final.notes.length} 个最终音符，${final.gaps.length} 段缺声。`);
    } catch (error) {
      setStatus(error.message || String(error));
    } finally {
      await teardownMic();
      session = null;
      setBusy(false);
    }
  }

  return { stop };
}
