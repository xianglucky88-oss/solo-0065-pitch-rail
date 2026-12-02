# 音高轨 · 单声部音准台

    从独奏或哼唱提取可复听的音高曲线，按音符检查偏差和颤动。

    支持时长最多 12 秒、采样率 8–48 kHz 的单声道或立体声 PCM16 WAV。载入后选择基准 A4、音高搜索区间和可信度。结果包含分帧音高、可信度、音分偏差和连续音符区间。可点击区间定位试听，并下载逐帧 CSV。复调录音中的多个音高会落入同一个单声部估计。

    ## 构建与运行

    需要 Go 1.22 或更新版本和支持 ES Modules 的浏览器。项目使用 Go 标准库，网页资源嵌入可执行文件，前端使用原生 HTML、CSS、JavaScript。构建和运行无需安装前端依赖。

    ```text
    go test ./...
    go build .
    go run .
    ```

    打开 `http://127.0.0.1:8165`。可用 `go run . -addr 127.0.0.1:9090` 指定其他端口。默认只在本机提供服务。

    `GET /api/demo` 获取完整示例输入；`POST /api/run` 接受相同 JSON 结构并返回处理结果。浏览器中的高级输入可以粘贴或载入该结构。所有处理状态在请求或页面中，重启服务无需迁移数据。

## 慢练稿（选区保音高放慢）

    在结果页的「慢练稿 · 只把选区放慢」卡片中，可在原音高轨（波形 + 音高曲线 + 音符带）上拖动「起/止」切点，或直接按原录音采样帧输入两个切点：起始帧含、结束帧不含，切点可以落在持续音中。倍率范围 1.25–2.00。

    生成规则与成品契约：

    - 仅 `[startFrame, endFrame)` 选区被拉长；选区前后的未选 PCM 逐样保留（单声道输入按 int16 原样拷贝，立体声按与分析路径一致的 signed 平均下混）。
    - 选区成品帧数 = `roundHalfUp((endFrame-startFrame) × ratio)`，即乘倍率后半帧向上取整（`.5` 进一）。
    - 成品始终是原采样率、单声道、PCM16 WAV；拉伸使用端点锚定的 WSOLA 重叠相加（颗粒为原采样未重采样片段，音高不变），两个接点的首尾样点被钉在原切点波形上，保证跨接点相邻样点差与原切点跨缝样点一致。
    - 页面保留原音准表与原录音时标：点击表中音符（如 G4）会按表内记录的源位置，经帧映射跳到慢练稿对应成品位置；「原录音 / 慢练稿」两种模式共享同一演奏位置，切换往返误差为采样映射精度（远小于 10 ms）。
    - 试听 `<audio>` 与「下载慢练稿 WAV」使用同一个 Blob（同一份慢练稿）。

    接口：

    - `GET /api/slow-demo`：返回题目试例（4 秒、44.1 kHz：0–1.2 s 为偏高的 445 Hz，1.2–1.5 s 休止，1.5–2.9 s 为 392 Hz，3.3 s 进入后一句 523.25 Hz），并带建议切点 `[22050, 110250)` 与倍率 `1.5`；页面首启即载入该试例并自动生成 220500 帧的慢练稿。末切点后移一帧（`endFrame=110251`）时成品为 220501 帧。
    - `POST /api/stretch`：JSON `{wav( base64 PCM16 WAV), startFrame, endFrame, ratio}`，返回 `{wav(base64 WAV), rate, channels, sourceFrames, startFrame, endFrame, selectedFrames, ratio, stretchFrames, outputFrames}`。
    - `POST /api/slow`：同功能的宽容别名接口（接受 `start/end/startSample/...`、`speed/factor/stretch`、`audio/wavBase64` 等别名，并额外返回 `frames/start/end/speed/wavBase64`）。
    - `POST /api/slow.wav`：同样请求体，直接返回 `audio/wav` 二进制，响应头带 `X-Output-Frames` 等计数。

    验收测试 `go test ./...` 中的 `TestSlowDraftAcceptance` / `TestSlowDraftEndFramePlusOne` 等用例完整校验 220500/220501 帧计数、逐样保留、两个持续音 ≤5 音分、休止段安静、接点相邻差 ≤ 原切点 ±10 ms 最大相邻差的 1.2 倍、392 Hz 约 2.0 s 与后一句 4.3 s 起音，以及 HTTP 流程。

## 平台

Linux、macOS 与 Windows 上均可直接运行 `go build .`。如果从其他系统为 Linux x86-64 创建可执行文件，可在 POSIX Shell 中执行 `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build .`。同一源码支持 ARM64，把 `GOARCH` 改为 `arm64` 即可。
