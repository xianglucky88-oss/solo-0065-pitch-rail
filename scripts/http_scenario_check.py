#!/usr/bin/env python3
"""对正在运行的 pitch-rail 服务执行任务叙述的交接场景核对。

用法：python3 scripts/http_scenario_check.py [base_url]
默认 http://127.0.0.1:8165
只使用 Python 标准库。
"""
import json
import sys
import urllib.request
import urllib.error

BASE = sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:8165"
failures = []
passed = 0


def check(name, cond, detail=""):
    global passed
    if cond:
        passed += 1
        print(f"PASS {name}" + (f" — {detail}" if detail else ""))
    else:
        failures.append(name)
        print(f"FAIL {name} — {detail}")


def call(method, path, body=None, raw=False):
    data = None
    headers = {}
    if body is not None:
        data = json.dumps(body).encode()
        headers["Content-Type"] = "application/json"
    req = urllib.request.Request(BASE + path, data=data, headers=headers, method=method)
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            payload = resp.read()
            return resp.status, (payload if raw else json.loads(payload.decode()))
    except urllib.error.HTTPError as e:
        payload = e.read()
        try:
            return e.code, json.loads(payload.decode())
        except Exception:
            return e.code, payload


def main():
    status, scenario = call("GET", "/api/handover/scenario")
    check("场景夹具端点 200", status == 200, f"HTTP {status}")
    check("三个选窗中心", scenario["centers"] == [1.231, 1.248, 6.841], str(scenario["centers"]))
    check("吸附帧 71/72/401", scenario["frameIndices"] == [71, 72, 401], str(scenario["frameIndices"]))
    check("源为 44.1kHz 双声道",
          scenario["mainComplete"]["source"]["rate"] == 44100 and
          scenario["mainComplete"]["source"]["channels"] == 2 and
          scenario["sourceFrames"] == 352800)
    check("主件不含分析结果字段", "frames" not in scenario["mainComplete"] and "results" not in scenario["mainComplete"])

    status, review = call("POST", "/api/handover/review", scenario["mainComplete"])
    check("完整主件复查 200", status == 200, f"HTTP {status} {review}")
    check("完整主件三窗就绪", review.get("readyCount") == 3, str(review.get("readyCount")))
    check("完整计划无断点", review["plan"]["breakpoint"] is None)
    segs = [[s["start"], s["end"]] for s in review["plan"]["segments"]]
    check("完整计划段 [53228,56096)+[300629,302747)", segs == [[53228, 56096], [300629, 302747]], str(segs))
    for i, want_hz in enumerate((440.07, 440.06, 392.04)):
        r = review["windows"][i]["result"]
        check(f"窗{i+1} 重算有声且频率≈{want_hz}",
              r and r["hz"] is not None and abs(r["hz"] - want_hz) < 0.5 and r["confidence"] > 0.9,
              json.dumps(r, ensure_ascii=False)[:160])
    # 与发件方参照值逐值一致（场景夹具 baseline 由同一后端生成）
    for i, bl in enumerate(scenario["baseline"]):
        check(f"窗{i+1} 与整份源参照 DeepEqual",
              review["windows"][i]["result"] == bl["result"])

    status, mr = call("POST", "/api/handover/review", scenario["mainMissingShared"])
    w0, w1, w2 = mr["windows"]
    check("缺 54000：窗1/2 missing-samples 且仅缺 [54000]",
          w0["status"] == "missing-samples" and w0["missing"] == [54000] and
          w1["status"] == "missing-samples" and w1["missing"] == [54000],
          f"{w0['status']} {w0['missing']} / {w1['status']} {w1['missing']}")
    check("缺 54000：窗3 仍就绪且值一致",
          w2["status"] == "ready" and w2["result"] == scenario["baseline"][2]["result"])
    check("断点为 54000", mr["plan"]["breakpoint"] == 54000 and mr["plan"]["missing"] == [54000])

    status, wrong = call("POST", "/api/handover/apply", {
        "handover": scenario["mainMissingShared"],
        "recovery": scenario["recoveryWrong"],
    })
    check("错批恢复件返回 409 batch-mismatch",
          status == 409 and wrong.get("code") == "batch-mismatch", f"HTTP {status} {wrong}")

    status, applied = call("POST", "/api/handover/apply", {
        "handover": scenario["mainMissingShared"],
        "recovery": scenario["recoveryShared"],
    })
    check("正确恢复件应用 200", status == 200, f"HTTP {status} {applied if status != 200 else ''}")
    check("补入位置 [54000]", applied.get("report", {}).get("applied") == [54000])
    check("恢复后三窗就绪且值与参照一致",
          applied["review"]["readyCount"] == 3 and
          all(applied["review"]["windows"][i]["result"] == scenario["baseline"][i]["result"] for i in range(3)))
    rec_frame = scenario["recoveryShared"]["frames"][0]
    check("恢复件携带双声道 4 字节 PCM", len(__import__("base64").b64decode(rec_frame["pcm"])) == 4)

    status, wav3 = call("POST", "/api/handover/audition",
                        {"handover": scenario["mainMissingShared"], "frameIndex": 401}, raw=True)
    check("第三窗点听返回 WAV", status == 200 and isinstance(wav3, bytes) and wav3[:4] == b"RIFF" and
          len(wav3) == 44 + (302747 - 300629) * 4, f"HTTP {status} len={len(wav3) if isinstance(wav3, bytes) else '-'}")
    status, _ = call("POST", "/api/handover/audition",
                     {"handover": scenario["mainMissingShared"], "frameIndex": 71})
    check("缺证窗点听返回 409", status == 409, f"HTTP {status}")

    status, me = call("POST", "/api/handover/review", scenario["mainMissingExclusive"])
    check("缺 301000：仅窗3 缺 [301000]",
          me["windows"][0]["status"] == "ready" and me["windows"][1]["status"] == "ready" and
          me["windows"][2]["status"] == "missing-samples" and me["windows"][2]["missing"] == [301000] and
          me["plan"]["breakpoint"] == 301000)
    status, applied_me = call("POST", "/api/handover/apply", {
        "handover": scenario["mainMissingExclusive"],
        "recovery": scenario["recoveryShared"],  # 同批但只含 54000
    })
    check("独占缺帧主件+同批(54000)恢复件仍 200 且窗3 仍缺",
          status == 200 and applied_me["review"]["windows"][2]["status"] == "missing-samples" and
          applied_me["review"]["plan"]["breakpoint"] == 301000, f"HTTP {status}")

    # 发件构建端点（用场景 WAV 与三个中心重新构建）。
    status, built = call("POST", "/api/handover/build", {
        "wav": scenario["wav"],
        "a4": 440, "low": 80, "high": 1000, "threshold": 0.6, "hopMs": 17,
        "selections": [{"center": c} for c in scenario["centers"]],
    })
    check("build 端点按中心重建主件", status == 200 and
          [w["frameIndex"] for w in built["handover"]["windows"]] == [71, 72, 401],
          f"HTTP {status}")

    print(f"\n{passed} 项通过，{len(failures)} 项失败")
    if failures:
        print("失败：" + ", ".join(failures))
        sys.exit(1)


if __name__ == "__main__":
    main()
