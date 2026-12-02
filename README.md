# 音高轨 · 单声部音准台

    从独奏或哼唱提取可复听的音高曲线，按音符检查偏差和颤动。

    支持时长最多 12 秒、采样率 8–48 kHz 的单声道或立体声 PCM16 WAV。载入后选择基准 A4、音高搜索区间和可信度。结果包含分帧音高、可信度、音分偏差、连续音符区间，以及证据不足的候选段。可点击音符只回放该音符自己的原声区间（到区间终点自动停止），也可下载逐帧 CSV。复调录音中的多个音高会落入同一个单声部估计。

    音域下限可设到 25 Hz，覆盖任务验收要求的 32.7 Hz（C1）宽音域练习；帧间隔支持 10–40 ms，验收配置为 40 ms。

## 宽音域与短高音的多尺度判定

低音（如 32.7 Hz，周期约 245 样本）需要足够长的干净证据，而 24 ms 的 880 Hz 短高音（约 21 个周期）又不能被长窗拖散。本项目的处理方式：

1. **细粒度能量分割**：4 ms 块 / 2 ms 跳变做活动段检测，并用因果短窗与样本级吸附精修起止；30 ms 以上的已确认停顿是硬边界，长窗不会吞掉停顿。
2. **证据窗严格裁剪**：每个时间格（默认 40 ms）使用围绕格心、长度 1–8 格的多档证据窗，所有窗口都裁剪在所属活动段内；跨越停顿或包含另一个音的证据不参与该格判定，也不参与该音符的音分计算。
3. **周期数证据门控**：测得音高后要求证据长度至少约 2.5 个周期才确认。50 ms 的 32.7 Hz 片段只有约 1.6 个周期，会被标记为 `insufficient`（证据不足），不产生 C1 音符，但在 `regions` 中给出原因和可点听的“可能的起点范围”。
4. **时间格投影**：不同长度的证据都投影回同一套 40 ms 时间格，每格至多一个音高判定；录音首尾不足一格的部分只按实际样本建格与判断，不补零。
5. **精确音符区间**：`notes[].start/end` 来自样本级边界而非帧量化，因此 24 ms 短高音的两端可稳定落在实际起止 ±4 ms 内，音分误差不超过 8 音分。

## 验收录音与测试

`scripts/make_acceptance.py`（仅用 Python 标准库）按规格生成两份 8 kHz 单声道录音到 `acceptance/`，并写出可直接 POST 的 `request-*.json`（`hopMs=40`、`low=32`）：

- `acceptance-full-...wav`：32.7 Hz 低音 `[0, 222 ms)`，停顿 30 ms `[222, 252 ms)`，880 Hz 高音 `[252, 276 ms)`（24 ms），其余静音。
- `acceptance-truncated-50ms-low-...wav`：只保留开头 50 ms 低音，高音与其余时刻不变。

```text
python3 -I scripts/make_acceptance.py
go test ./...
```

`acceptancecheck` 是独立测试包（只走 `/api/run` 的 HTTP 契约，自带 WAV 合成），断言：完整录音量出 32.7 Hz 并给出连续 C1 与 A5；截短版无 C1 且出现证据不足段与起点试听范围；两份录音的 A5 区间端点误差 ≤4 ms、音分误差 ≤8；40 ms 时间格等间隔且关键格音高正确。

也可以启动服务后用生成的请求手工验收：

```text
go run .
curl -s -X POST http://127.0.0.1:8165/api/run \
  -H 'Content-Type: application/json' \
  --data @acceptance/request-full.json | python3 -m json.tool
```

浏览器中打开 `http://127.0.0.1:8165`，载入 `acceptance/` 下的 WAV（或粘贴 `request-*.json` 到高级 JSON 输入），点击 `A5` 音符只会播放 252–276 ms 的原声并在 276 ms 停止；截短版页面会显示“证据不足”卡片，其中按钮可试听可能的起点范围。

## 构建与运行

需要 Go 1.22 或更新版本和支持 ES Modules 的浏览器。项目使用 Go 标准库，网页资源嵌入可执行文件，前端使用原生 HTML、CSS、JavaScript。构建和运行无需安装前端依赖。

```text
go test ./...
go build .
go run .
```

打开 `http://127.0.0.1:8165`。可用 `go run . -addr 127.0.0.1:9090` 指定其他端口。默认只在本机提供服务。

`GET /api/demo` 获取完整示例输入；`POST /api/run` 接受相同 JSON 结构并返回处理结果。响应在原有 `frames`、`notes`、`csv` 之外新增：

- `duration`：重采样到 8 kHz 后的录音时长（秒）。
- `frames[].status`：`voiced` / `silence` / `insufficient`；`frames[].evidenceMs` 为该格实际使用的干净证据长度。
- `notes[].hz`、`notes[].confidence`、`notes[].status`：音符级实测频率与可信度；`notes` 只包含已确认音符。
- `regions[]`：每个能量切出的证据段；已确认段 `status="confirmed"` 并带音符信息，证据不足段 `status="insufficient"`、带 `reason`（中文原因）与 `candidateRanges`（可试听区间）。

浏览器中的高级输入可以粘贴或载入该结构。所有处理状态在请求或页面中，重启服务无需迁移数据。

## 平台

Linux、macOS 与 Windows 上均可直接运行 `go build .`。如果从其他系统为 Linux x86-64 创建可执行文件，可在 POSIX Shell 中执行 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build .`。同一源码支持 ARM64，把 `GOARCH` 改为 `arm64` 即可。
