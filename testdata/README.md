# 双师演练产物

这些文件由 `go run ./cmd/dump-scenario` 基于内置演示录音（`GET /api/demo` 的同一份 WAV）与同一份初始估计生成，对应任务叙述的完整验收场景：

- `lesson-demo.wav` — 源录音（2.0s，8 kHz 单声道 PCM16；A4 长音 0.034–0.914s，远处 G4 1.034–1.934s）。
- `draft-teacher-a-split-tail.json` — 老师甲的离线稿：在 0.694s 把 A4 长音尾端划出 0.220s 的短音（0.694–0.914s，11 个有效帧）。
- `draft-teacher-b-distant-rename.json` — 老师乙的离线稿（并行接收情形）：把远处 G4 订正为 G♯4；与甲的拆分范围不相交。
- `draft-teacher-b-tail-conflict.json` — 老师乙的离线稿（冲突情形）：订正的正是甲划出的尾段（核准为 A♯4），两份稿在 0.694–0.914s 上标签互斥。
- `merge-clean.json` — 甲稿 + 远处订正乙稿的合并结果：`ready=true`、无冲突，3 个核准区间（A4 长余段、A4 尾短音、G♯4 远处音，核准音分分别约 +0.8 / +1.2 / -99.3）。
- `merge-conflict-pending.json` — 甲稿 + 尾段订正乙稿的合并结果：1 个冲突 `conflict-1`，共同受影响原声范围 0.694–0.914s；未裁决前该段不在 `accepted` 中，其余 A4 长余段与 G4 远处段仍可用。
- `merge-conflict-resolved.json` — 对 `conflict-1` 选择乙（A♯4）后的合并结果：`ready=true`，裁决段核准音分约 -98.8（按 A♯4 目标音高与尾段 11 个有效帧计算）。

浏览器中可直接用“② 两份离线稿交接”的文件选择器载入 `lesson-demo.wav` 与任意两份草稿复现；页面上的“演练一/演练二”按钮通过 `GET /api/review/scenario` 提供等价的在线版本。所有草稿都带 `source.fingerprint`（对格式参数与全部 PCM 样点字节的 SHA-256）；换一份样点不同的录音，即使文件名相同，合并也会以 `SOURCE_MISMATCH` 拒绝套用。
