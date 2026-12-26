package main

import (
	"archive/zip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 公開用のビルド（`_cmd/build.go dist`）が、描いた盤だけのモデルしか通さないことを確かめる。
//
// ⚠️ **ここが緩むと、中継の画面から作ったモデルを公開しうる**（モデルを配ることは、元の盤の画像を
// 配ることとほぼ同じ）。build.go は `go run` 用の 1 ファイルなので、組み立てて外から呼ぶ。
func TestPublicModelCheck(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "build.exe")
	if out, err := exec.Command("go", "build", "-o", bin, "../build.go").CombinedOutput(); err != nil {
		t.Fatalf("build.go を組み立てられません: %v\n%s", err, out)
	}
	const good = `{"source":"synth","samples":36000,"files":["training_data_v11.bin.gz","strip_data_v1.bin.gz"]}`
	files := []string{"training_data_v11.bin.gz", "strip_data_v1.bin.gz"}

	for _, tt := range []struct {
		name   string
		record string // 空なら export.json を置かない
		files  []string
		want   string // 止まる理由に出る語。空なら通る
	}{
		{"描いた盤だけ", good, files, ""},
		{"手元の局面から作ったもの（出所なし）", strings.Replace(good, `"source":"synth",`, "", 1), files, "drawn boards"},
		{"出所が違う", strings.Replace(good, "synth", "ui", 1), files, "drawn boards"},
		{"記録なし", "", files, "export.json"},
		{"記録が壊れている", "{", files, "broken"},
		{"記録にファイルの一覧が無い", `{"source":"synth"}`, files, "lists no files"},
		{"前のモデルが残っている", good, append([]string{"training_data_v10.bin.gz"}, files...), "training_data_v10.bin.gz"},
		{"圧縮しない版が残っている", good, append([]string{"training_data_v11.bin"}, files...), "training_data_v11.bin"},
		{"下のフォルダに何かある", good, append([]string{"old/training_data_v11.bin.gz"}, files...), "old"},
		{"足りない", good, files[:1], "missing"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			put := func(name, body string) {
				p := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			for _, f := range tt.files {
				put(f, "x")
			}
			if tt.record != "" {
				put("export.json", tt.record)
			}
			out, err := exec.Command(bin, "checkmodel", dir).CombinedOutput()
			switch {
			case tt.want == "" && err != nil:
				t.Errorf("通るはずが止まった: %v\n%s", err, out)
			case tt.want != "" && err == nil:
				t.Errorf("止まるはずが通った\n%s", out)
			case tt.want != "" && !strings.Contains(string(out), tt.want):
				t.Errorf("理由に %q が無い\n%s", tt.want, out)
			}
		})
	}
}

// 公開する exe に焼き込む入門用モデルは、番号と中身を決めてある（`_cmd/starter-model.txt`）。
// 公開ページの zip が差し替わったり、別の番号のものを渡したりしたら、何も置かずに止まること。
func TestFetchModelRejects(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "build.exe")
	if out, err := exec.Command("go", "build", "-o", bin, "../build.go").CombinedOutput(); err != nil {
		t.Fatalf("build.go を組み立てられません: %v\n%s", err, out)
	}
	const record = `{"source":"synth","version":1,"samples":1,"files":["training_data_v11.bin.gz","strip_data_v1.bin.gz"]}`
	for _, tt := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"中身が決めたものと違う", map[string]string{"starter/export.json": record, "starter/training_data_v11.bin.gz": "x", "starter/strip_data_v1.bin.gz": "x"}, "is not the file listed"},
		{"足りない", map[string]string{"starter/export.json": record}, "file does not exist"},
		{"モデルの zip でない", map[string]string{"README.txt": "x"}, "export.json"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := filepath.Join(t.TempDir(), "model.zip")
			f, err := os.Create(src)
			if err != nil {
				t.Fatal(err)
			}
			w := zip.NewWriter(f)
			for name, body := range tt.files {
				e, err := w.Create(name)
				if err == nil {
					_, err = e.Write([]byte(body))
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := w.Close(); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			dst := filepath.Join(t.TempDir(), "model")
			out, err := exec.Command(bin, "fetchmodel", "-zip", src, dst).CombinedOutput()
			if err == nil || !strings.Contains(string(out), tt.want) {
				t.Errorf("%q で止まるはず: %v\n%s", tt.want, err, out)
			}
			if _, err := os.Stat(dst); !os.IsNotExist(err) {
				t.Errorf("止まったのにフォルダができている: %v", err)
			}
		})
	}
}
