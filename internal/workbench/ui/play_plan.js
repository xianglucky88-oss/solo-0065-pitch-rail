// 交接复听的纯逻辑：分析网格几何、区间合并、连续复听游标推进。
// 与 Go 端 frames.go / handover.go / playback.go 的语义保持一致，
// 不依赖 DOM，可直接用 Node 做脚本核对。

export const ANALYSIS_RATE = 8000;
export const FRAME_SIZE = 384;

export function hopSamples(hopMs) {
  return (hopMs * ANALYSIS_RATE) / 1000; // hopMs 为整数毫秒时结果为整数
}

export function frameCenterTime(frameIndex, hopMs) {
  const at = frameIndex * hopSamples(hopMs);
  return (at + FRAME_SIZE / 2) / ANALYSIS_RATE;
}

// 中心秒数吸附到最近的分析帧序号（与 Go resolveFrameIndex 相同）。
export function resolveFrameIndex(centerSeconds, hopMs) {
  const hopSeconds = hopMs / 1000;
  const centerOffset = FRAME_SIZE / 2 / ANALYSIS_RATE;
  return Math.round((centerSeconds - centerOffset) / hopSeconds);
}

// 所选分析帧必需的零基原采样帧半开区间（重采样支撑范围）。
export function windowSourceRange(rate, hopMs, frameIndex) {
  const at = frameIndex * hopSamples(hopMs);
  const start = Math.floor((at * rate) / ANALYSIS_RATE);
  const end = Math.floor(((at + FRAME_SIZE) * rate - 1) / ANALYSIS_RATE) + 1;
  return [start, end];
}

// 合并重叠或相邻的半开区间，返回按起点排序的并集（重叠样本只听一次）。
export function mergeRanges(ranges) {
  const sorted = ranges
    .map(([start, end]) => [start, end])
    .sort((a, b) => a[0] - b[0]);
  const merged = [];
  for (const [start, end] of sorted) {
    const current = merged[merged.length - 1];
    if (current && start <= current[1]) {
      current[1] = Math.max(current[1], end);
    } else {
      merged.push([start, end]);
    }
  }
  return merged;
}

export function formatOriginalTime(position, rate) {
  if (!Number.isFinite(position) || !rate) return '–';
  const seconds = position / rate;
  const minutes = Math.floor(seconds / 60);
  const rest = seconds - minutes * 60;
  const secText = rest.toFixed(3).padStart(6, '0');
  return minutes > 0 ? `${minutes}:${secText}` : `${seconds.toFixed(3)} s`;
}

// 解析“54000, 54001”“53978..55345”“53978-55345”之类的帧位置输入，
// 返回去重升序的非负整数数组；区间按闭区间展开。
export function parsePositionList(text) {
  const positions = new Set();
  const tokens = String(text ?? '').split(/[\s,;，、]+/).filter(Boolean);
  for (const token of tokens) {
    const range = token.match(/^(\d+)\s*(?:\.\.|—|–|-|~)\s*(\d+)$/);
    if (range) {
      let a = Number(range[1]);
      let b = Number(range[2]);
      if (a > b) [a, b] = [b, a];
      if (b - a > 200000) throw new Error(`位置区间过大：${token}`);
      for (let p = a; p <= b; p++) positions.add(p);
    } else if (/^\d+$/.test(token)) {
      positions.add(Number(token));
    } else {
      throw new Error(`无法识别的帧位置：${token}`);
    }
  }
  return [...positions].sort((a, b) => a - b);
}

/**
 * 连续复听游标推进一步。plan 为服务端复查返回的 PlayPlan：
 * { segments:[{start,end}], runs:[{start,end}], latestEnd }。
 * 返回：
 *  - play: 本次应播放的帧区间 [from,to)（可能为 null）
 *  - cursor: 推进后的下一帧位置
 *  - stopped/stopAt: 撞上计划内最早缺样断点
 *  - finished: 已到计划末尾
 *  - segmentEnded: 播放段恰好到所选区间末尾（下一步可跳过未选间隔）
 */
export function nextPlayback(plan, cursor) {
  const segments = plan?.segments ?? [];
  if (segments.length === 0 || cursor >= plan.latestEnd) {
    return { play: null, cursor, stopped: false, stopAt: null, finished: true, segmentEnded: false };
  }
  let segmentIndex = -1;
  for (let i = 0; i < segments.length; i++) {
    if (cursor < segments[i].end) {
      segmentIndex = i;
      break;
    }
  }
  if (segmentIndex === -1) {
    return { play: null, cursor, stopped: false, stopAt: null, finished: true, segmentEnded: false };
  }
  const segment = segments[segmentIndex];
  if (cursor < segment.start) cursor = segment.start; // 跳过两段所选窗之间的未选时段

  const runs = plan.runs ?? [];
  let runIndex = -1;
  for (let i = 0; i < runs.length; i++) {
    const run = runs[i];
    if (run.start >= segment.end) break;
    if (run.end <= segment.start) continue;
    if (run.start <= cursor && cursor < run.end) {
      runIndex = i;
      break;
    }
  }
  if (runIndex === -1) {
    // 游标落在所选段内的缺样位置：断点即此位置，不播放它。
    return { play: null, cursor, stopped: true, stopAt: cursor, finished: false, segmentEnded: false };
  }
  const run = plan.runs[runIndex];
  const from = Math.max(cursor, run.start);
  const to = run.end;
  if (to < segment.end) {
    // 运行段因缺帧结束：播放 [from,to) 后停在 to（首个缺失帧）。
    return { play: { start: from, end: to }, cursor: to, stopped: true, stopAt: to, finished: false, segmentEnded: false };
  }
  return { play: { start: from, end: to }, cursor: to, stopped: false, stopAt: null, finished: false, segmentEnded: true };
}
