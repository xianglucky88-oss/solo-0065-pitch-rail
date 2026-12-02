// 纯 JS 复听计划器的场景核对：镜像 Go 端 RunAcceptanceChecks 中的
// 断点/游标数字，确保浏览器实现与后端语义一致。
// 运行：node scripts/check_play_plan.mjs（或 npm run check:plan）
import assert from 'node:assert/strict';
import {
  resolveFrameIndex,
  windowSourceRange,
  mergeRanges,
  nextPlayback,
  parsePositionList,
  formatOriginalTime,
} from '../internal/workbench/ui/play_plan.js';

let failures = 0;
function check(name, cond, detail = '') {
  if (cond) {
    console.log(`PASS ${name}${detail ? ` — ${detail}` : ''}`);
  } else {
    failures++;
    console.error(`FAIL ${name} — ${detail}`);
  }
}

// 几何：17 ms 网格下三个中心 -> 71/72/401，区间与 Go 端一致。
check('中心吸附', [1.231, 1.248, 6.841].map(c => resolveFrameIndex(c, 17)).join(','),
  [71, 72, 401].join(','));
check('窗71区间', JSON.stringify(windowSourceRange(44100, 17, 71)), '[53228,55346]');
check('窗72区间', JSON.stringify(windowSourceRange(44100, 17, 72)), '[53978,56096]');
check('窗401区间', JSON.stringify(windowSourceRange(44100, 17, 401)), '[300629,302747]');

// 完整计划。
const completePlan = {
  segments: mergeRanges([[53228, 55346], [53978, 56096], [300629, 302747]]).map(([start, end]) => ({ start, end })),
  runs: [{ start: 53228, end: 56096 }, { start: 300629, end: 302747 }],
  missing: [],
  breakpoint: null,
  earliestStart: 53228,
  latestEnd: 302747,
};
check('完整合并段', JSON.stringify(completePlan.segments), '[{53228,56096},{300629,302747}]');

let cursor = completePlan.earliestStart;
const played = [];
let steps = 0;
while (steps++ < 10) {
  const step = nextPlayback(completePlan, cursor);
  if (step.finished) break;
  assert.ok(step.play, '完整计划不应出现无播放步');
  played.push(step.play);
  cursor = step.cursor;
}
check('完整一轮两段', JSON.stringify(played), '[{53228,56096},{300629,302747}]');

// 缺 54000 的计划：从开头只播到 [53228,54000)，停在 54000。
const missingSharedPlan = {
  segments: completePlan.segments,
  runs: [{ start: 53228, end: 54000 }, { start: 54001, end: 56096 }, { start: 300629, end: 302747 }],
  missing: [54000],
  breakpoint: 54000,
  earliestStart: 53228,
  latestEnd: 302747,
};
cursor = missingSharedPlan.earliestStart;
let step = nextPlayback(missingSharedPlan, cursor);
check('缺帧首轮播放前缀', JSON.stringify(step.play), '{start:53228,end:54000}');
check('前缀后停在 54000', step.stopped === true && step.stopAt === 54000 && step.cursor === 54000);

// 仍缺证时点继续：立即停在同一断点、无播放。
step = nextPlayback(missingSharedPlan, 54000);
check('未补件继续仍停 54000', step.play === null && step.stopped && step.stopAt === 54000);

// 正确恢复后计划（段已合并），从 54000 继续：第一帧就是 54000。
const recoveredPlan = completePlan; // 断点消失、运行段连续
step = nextPlayback(recoveredPlan, 54000);
check('恢复后继续首段从 54000 起', JSON.stringify(step.play), '{start:54000,end:56096}');
cursor = step.cursor;
step = nextPlayback(recoveredPlan, cursor);
check('跳过未选间隔后播第三窗', JSON.stringify(step.play), '{start:300629,end:302747}');
cursor = step.cursor;
step = nextPlayback(recoveredPlan, cursor);
check('第三窗后完成', step.finished === true);

// 缺 301000：先完整听完前两窗并集，再播 [300629,301000) 停在 301000。
const missingExclusivePlan = {
  segments: completePlan.segments,
  runs: [{ start: 53228, end: 56096 }, { start: 300629, end: 301000 }, { start: 301001, end: 302747 }],
  missing: [301000],
  breakpoint: 301000,
  earliestStart: 53228,
  latestEnd: 302747,
};
cursor = missingExclusivePlan.earliestStart;
step = nextPlayback(missingExclusivePlan, cursor);
check('独占缺帧：先播前两窗并集', JSON.stringify(step.play), '{start:53228,end:56096}');
cursor = step.cursor;
step = nextPlayback(missingExclusivePlan, cursor);
check('独占缺帧：第三窗播到 300999', JSON.stringify(step.play), '{start:300629,end:301000}');
check('停在 301000', step.stopped && step.stopAt === 301000 && step.play.end - 1 === 300999);

// 位置输入解析与时间显示。
check('位置列表解析', JSON.stringify(parsePositionList('54000, 54001  53978..53980')),
  JSON.stringify([53978, 53979, 53980, 54000, 54001]));
check('原录音时间显示', formatOriginalTime(54000, 44100), '1.224 s');

if (failures) {
  console.error(`\n${failures} 项 JS 计划核对失败`);
  process.exit(1);
}
console.log('\nJS 复听计划全部核对通过');
