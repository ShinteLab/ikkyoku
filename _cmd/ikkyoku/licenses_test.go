package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 公開する zip に入れるライセンス表記（`_cmd/licenses.go`）が、**表記の無いものを見つけたら止まる**ことを確かめる。
//
// ⚠️ **ここが緩むと、依存を足したときに表記の無いまま公開しうる。** licenses.go は `go run` 用の 1 ファイルなので、
// 組み立てて外から呼ぶ。見るのは小さな作り物のアプリ（本物の一覧は dist が exe から作る）。
func TestLicenses(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	tool := filepath.Join(t.TempDir(), "licenses.exe")
	command := func(dir, name string, args ...string) (string, error) {
		cmd := exec.Command(name, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "CGO_ENABLED=0")
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := command(root, "go", "build", "-o", tool, "./_cmd/licenses.go"); err != nil {
		t.Fatalf("licenses.go を組み立てられません: %v\n%s", err, out)
	}

	const goMod = "module app\n\ngo 1.26\n\nrequire example.com/lib v1.0.0\n\nreplace example.com/lib => ./lib\n"
	const grant = "Permission is hereby granted, free of charge, to any person"
	for _, tt := range []struct {
		name  string
		put   map[string]string // 土台のアプリに上書きする。空の文字列なら消す
		after map[string]string // exe を作った後の上書き
		want  string            // 止まる理由に出る語。空なら通る
	}{
		{name: "そろっている"},
		{name: "Go のモジュールに無い", put: map[string]string{"lib/LICENSE": ""}, want: "Go module example.com/lib"},
		{name: "npm のパッケージに無い", put: map[string]string{"frontend/node_modules/ui/LICENSE": ""}, want: "npm ui"},
		{name: "表記の無いアイコン集", put: map[string]string{"frontend/src/b.ts": `import { MdX } from "react-icons/md";`}, want: "react-icons/md"},
		{name: "exe が古い", after: map[string]string{"go.mod": strings.Replace(goMod, "v1.0.0", "v1.1.0", 1)}, want: "Build it again"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			put := func(files map[string]string) {
				for name, body := range files {
					p := filepath.Join(dir, filepath.FromSlash(name))
					if body == "" {
						if err := os.Remove(p); err != nil {
							t.Fatal(err)
						}
						continue
					}
					if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
						t.Fatal(err)
					}
				}
			}
			put(map[string]string{
				"go.mod":      goMod,
				"main.go":     "package main\n\nimport \"example.com/lib/sub\"\n\nfunc main() { sub.F() }\n",
				"lib/go.mod":  "module example.com/lib\n\ngo 1.26\n",
				"lib/LICENSE": "lib の LICENSE",
				// ほかから取り込んだコード（フォルダの LICENSE と、ソースに書かれた許諾の文）
				"lib/sub/LICENSE": "sub の LICENSE",
				"lib/sub/sub.go":  "// Copyright 2001 Someone\n//\n// " + grant + "\n\npackage sub\n\nfunc F() {}\n",
				"frontend/package-lock.json": `{"packages":{"":{},"node_modules/ui":{"version":"1.2.3"},` +
					`"node_modules/builder":{"version":"9.9.9","dev":true}}}`,
				"frontend/node_modules/ui/LICENSE": "ui の LICENSE",
				"frontend/src/a.ts":                `import { FiX } from "react-icons/fi";`,
			})
			put(tt.put)
			exe := filepath.Join(dir, "app.exe")
			if out, err := command(dir, "go", "build", "-o", exe, "."); err != nil {
				t.Fatalf("作り物のアプリを組み立てられません: %v\n%s", err, out)
			}
			put(tt.after)

			out, err := command(root, tool, "-app", dir, "-exe", exe)
			if tt.want != "" {
				if err == nil || !strings.Contains(out, tt.want) {
					t.Errorf("%q で止まるはず: err=%v\n%s", tt.want, err, out)
				}
				return
			}
			if err != nil {
				t.Fatalf("通るはずが止まった: %v\n%s", err, out)
			}
			for _, s := range []string{"example.com/lib v1.0.0\n", "lib の LICENSE", "sub の LICENSE",
				"Copyright 2001 Someone\n\n" + grant, "npm ui 1.2.3", "ui の LICENSE", "Cole Bemis", "The Go Authors"} {
				if !strings.Contains(out, s) {
					t.Errorf("%q が無い", s)
				}
			}
			if strings.Contains(out, "builder") {
				t.Error("ビルドにしか使わない npm のパッケージまで載っている")
			}
		})
	}
}
