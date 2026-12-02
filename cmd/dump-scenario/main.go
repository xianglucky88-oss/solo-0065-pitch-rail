// dump-scenario 把任务叙述的双师演练产物写入 testdata/：
// 同一份演示源 WAV、老师甲的尾端拆分稿、老师乙的远处订正稿、
// 以及冲突情形的乙稿和三种合并结果（干净接收 / 待裁决 / 已裁决）。
package main

import (
	"encoding/json"
	"flag"
	"log"
	"os"
	"path/filepath"

	"example.com/pitch-rail/internal/workbench"
)

func main() {
	out := flag.String("out", "testdata", "输出目录")
	flag.Parse()
	if err := os.MkdirAll(*out, 0o755); err != nil {
		log.Fatal(err)
	}
	sc, err := workbench.BuildScenario()
	if err != nil {
		log.Fatal(err)
	}
	write := func(name string, v any) {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			log.Fatal(err)
		}
		b = append(b, '\n')
		if err := os.WriteFile(filepath.Join(*out, name), b, 0o644); err != nil {
			log.Fatal(err)
		}
		log.Printf("wrote %s (%d bytes)", name, len(b))
	}
	if err := os.WriteFile(filepath.Join(*out, "lesson-demo.wav"), sc.WAV, 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote lesson-demo.wav (%d bytes)", len(sc.WAV))
	write("draft-teacher-a-split-tail.json", sc.DraftA)
	write("draft-teacher-b-distant-rename.json", sc.DraftB)
	write("draft-teacher-b-tail-conflict.json", sc.ConflictDraftB)

	clean, err := workbench.MergeDrafts(workbench.MergeRequest{Drafts: []workbench.Draft{sc.DraftA, sc.DraftB}, WAV: sc.WAV})
	if err != nil {
		log.Fatal(err)
	}
	write("merge-clean.json", clean)
	pending, err := workbench.MergeDrafts(workbench.MergeRequest{Drafts: []workbench.Draft{sc.DraftA, sc.ConflictDraftB}, WAV: sc.WAV})
	if err != nil {
		log.Fatal(err)
	}
	write("merge-conflict-pending.json", pending)
	resolved, err := workbench.MergeDrafts(workbench.MergeRequest{
		Drafts:      []workbench.Draft{sc.DraftA, sc.ConflictDraftB},
		WAV:         sc.WAV,
		Resolutions: []workbench.Resolution{{ConflictID: pending.Conflicts[0].ID, Choice: "b"}},
	})
	if err != nil {
		log.Fatal(err)
	}
	write("merge-conflict-resolved.json", resolved)
}
