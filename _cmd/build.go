//go:build ignore

// build.go bumps the version, builds, installs and packages the apps in one script (the wails3 skill standard).
// It calls wails3, npm and git. It runs from the repository root (it moves there when called from elsewhere).
//
//	go run ./_cmd/build.go version                 print the current version (-next: next version, -all: where versionup goes)
//	go run ./_cmd/build.go versionup               bump the version, apply the build info and commit it (patch +1 if tag v+current exists; no tag)
//	go run ./_cmd/build.go versionup minor         bump minor (also major or 1.2.3; patch is the same as no argument)
//	go run ./_cmd/build.go sync                    apply the build info without bumping (no commit)
//	go run ./_cmd/build.go check                   check that the build info matches version (CI, before tagging)
//	go run ./_cmd/build.go install                 build all apps, stop running ones and copy them (-only, -dest, -model; shows next+Local)
//	go run ./_cmd/build.go deploy                  versionup -> build -> copy -> tag v+version (repositories with ciTags = false; -dest, -model)
//	go run ./_cmd/build.go dist                    make the release zips in dist/ (-model; stops unless the embedded model is made only of drawn boards)
//	go run ./_cmd/build.go model                   print the model to embed, or stop if there is none (-use <dir>: copy that one in first; wails3 task build:embed calls it)
//	go run ./_cmd/build.go checkmodel [dir]        only run that check (default: the model to embed)
//	go run ./_cmd/build.go fetchmodel <dir>        download the published starter model (_cmd/starter-model.txt) into dir, for dist -model (-zip: use a local zip)
//	go run ./_cmd/build.go audit                   run npm audit fix in every frontend and commit only package.json and the lock
//	go run ./_cmd/build.go audit -check            only run npm audit (changes nothing)
//	go run ./_cmd/build.go ldflags -next -label Local -commit   print the -X flags to embed (for build/<OS>/Taskfile.yml)
//
// The single source of the version is the one line in versionFile. versionup and sync copy it to each app's version,
// build/config.yml, frontend/package.json and package-lock.json, and regenerate the OS files (info.json, Info.plist...) with wails3 update build-assets.
//
// Personal values (copy destinations) go in _cmd/local.env as KEY=VALUE, outside Git (a worktree reads the main checkout's file).
//
//	DEPLOY_DEST=D:/Program Files/ikkyoku        destination for install and deploy
//
// install, deploy, dist and audit (except -check) do not run in a worktree by default, because wails3 build and npm rewrite node_modules
// (a worktree's node_modules is a junction to the main checkout; npm install replaces it with a real directory. See worktreeBuild).
//
// Standard library only (it runs with go run, so it must not add module dependencies).
//
// ikkyoku: 元は wails3 スキルのひな形（templates/build.go）。ひな形から変えた所には「ikkyoku:」を付けてある:
//   - 配る exe は wails3 build ではなく wails3 task build:embed で作る（認識器を焼き込む。App.BuildTask）
//   - install・deploy・dist の -model で、焼き込むモデルを入れ替える（MODEL_DIR として build:embed に渡す）
//   - 焼き込むモデルを写す・あるかを確かめる（model。build:embed の頭で Taskfile が呼ぶ）
//   - コピーと zip は exe だけ（App.ExeOnly）
//   - dist は、焼き込むモデルが描いた盤だけのものでなければ止まる（App.ModelDir・checkPublicModel。checkmodel で単独でも確かめられる）
//   - 公開する zip に焼き込むモデルは、suteme の公開ページから番号と中身を決めて取ってくる（fetchmodel・starterFile）
//   - dist の zip に、LICENSE と、入っているもののライセンス表記を入れる（App.Licenses・writeLicenses）

package main

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// ★ Only this block changes per repository

const (
	// 版の唯一の正
	versionFile = "_cmd/ikkyoku/version"
	// zip の名前とコミットのメッセージに使う名前
	repoName = "ikkyoku"
	// タグは CI（.github/workflows/release.yml）が PR のマージで打つ。手元では打たない（deploy は使えない）
	ciTags = true
	// 版上げのコミットのメッセージ。%[1]s が repoName、%[2]s が版（以前の local:deploy と同じ書き方）
	commitMessage = "chore: %[1]s %[2]s のビルド情報を反映する"
	// ビルド情報のコミットの 2 行目（空なら付けない）
	commitTrailer = "Glory to mankind."
	// true なら worktree でも install・deploy・dist・audit を動かす。
	// worktree の frontend/node_modules が本体へのジャンクションのとき、wails3 build と npm が実体のフォルダに置き換えて壊すので false
	worktreeBuild = false
)

// _cmd/ の下の Wails のアプリ
var apps = []App{
	{
		Name: "ikkyoku",
		Dir:  "_cmd/ikkyoku",
		// wails3 update build-assets の -name。以前の local:deploy と同じ（build/config.yml の productName も同じ）
		Product: "ikkyoku",
		// ⚠️ wails3 build にしない（認識器が焼き込まれず、学習データも配布モデルも無い所では盤面を読めない exe になる）
		BuildTask: "build:embed",
		// ⚠️ bin/ を丸ごとコピーしない（exe の隣に置くログのレベルの設定 ikkyoku-log.json を、bin/ で試したときのもので上書きしうる）
		ExeOnly: true,
		// 公開する exe に、中継やゲームの画面から作ったモデルを入れない
		ModelDir: "_cmd/ikkyoku/model",
		Licenses: "_cmd/licenses.go",
	},
}

// ---------------------------------------------------------------------------

// App is one Wails app under _cmd/
type App struct {
	Name         string  // name for -only; exe name (-binaryname of wails3 update build-assets, APP_NAME in Taskfile.yml)
	Dir          string  // directory with Taskfile.yml (from the root)
	Product      string  // -name of wails3 update build-assets (not read from config.yml)
	MacTask      string  // wails3 task that makes the macOS package; wails3 package if empty
	MacUniversal bool    // the macOS package is universal (changes the zip name and how Extras are built)
	Extras       []Extra // Go executables to put in the same bin/ (not Wails; CLIs etc.)
	BuildTask    string  // ikkyoku: ビルドに使う wails3 のタスク。空なら wails3 build
	ExeOnly      bool    // ikkyoku: bin/ から出すのを Name と Extras の exe だけにする。false なら bin/ を丸ごと
	ModelDir     string  // ikkyoku: BuildTask が exe に焼き込むモデルのフォルダ。dist が中身の出所を確かめる。空なら確かめない
	Licenses     string  // ikkyoku: できた exe に入っているもののライセンス表記を作る Go のファイル。dist が zip に入れる。空なら入れない
}

// Extra is a Go executable that is not Wails. Built with CGO_ENABLED=0, with the version passed by -X
type Extra struct {
	Name       string // exe name
	Pkg        string // package passed to go build (from the root)
	VersionVar string // variable that receives the version (-X <VersionVar>=<version>); not passed if empty
}

// buildInfoFiles are the files versionup and sync may rewrite (relative to the app directory). Only existing ones are committed
var buildInfoFiles = []string{
	"version",
	"build/config.yml",
	"build/darwin/Info.plist",
	"build/darwin/Info.dev.plist",
	"build/darwin/icons.icns",
	"build/linux/desktop",
	"build/linux/nfpm/nfpm.yaml",
	"build/windows/info.json",
	"build/windows/icon.ico",
	"build/windows/nsis/wails_tools.nsh",
	"build/windows/wails.exe.manifest",
	"frontend/package.json",
	"frontend/package-lock.json",
}

const usage = `usage: go run ./_cmd/build.go <command> [args]

commands:
  version [-next|-all]            print the current version (-next: next version, -all: tag status and where versionup goes)
  versionup [minor|major|X.Y.Z]   bump the version, apply the build info and commit (no argument: patch +1 if released; no tag)
  sync                            apply the build info without bumping (no commit)
  check                           check that the build info matches version
  install [-only name] [-dest dir] [-model dir]  build, stop running apps and copy them (shows next+Local)
  deploy [minor|major|X.Y.Z] [-dest dir] [-model dir]  versionup -> build -> copy -> tag v+version (when ciTags = false)
  dist [-model dir]               make the release zips in dist/ (stops unless the model is made only of drawn boards)
  model [-use dir]                print the model to embed (-use: copy this distribution model in first)
  checkmodel [dir]                only run that check (default: the model to embed)
  fetchmodel [-zip file] <dir>    put the published starter model (_cmd/starter-model.txt) in dir, for dist -model
  audit [-check] [npm args]       npm audit fix and commit only package.json and the lock (-check: only look)
  ldflags [-next] [-label L] [-commit]  print the -X flags to embed
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err := toRoot(); err != nil {
		fail(err)
	}
	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "version":
		err = cmdVersion(args)
	case "versionup":
		err = cmdVersionup(args)
	case "sync":
		err = cmdSync(args)
	case "check":
		err = cmdCheck(args)
	case "install":
		err = cmdInstall(args)
	case "deploy":
		err = cmdDeploy(args)
	case "dist":
		err = cmdDist(args)
	case "model":
		err = cmdModel(args)
	case "checkmodel":
		err = cmdCheckModel(args)
	case "fetchmodel":
		err = cmdFetchModel(args)
	case "audit":
		err = cmdAudit(args)
	case "ldflags":
		err = cmdLdflags(args)
	case "help", "-h", "--help":
		fmt.Print(usage)
	default:
		fmt.Fprint(os.Stderr, usage)
		err = fmt.Errorf("unknown command: %s", cmd)
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintf(os.Stderr, "build.go: %v\n", err)
	os.Exit(1)
}

// startDir is where build.go was called from (ikkyoku: model -use resolves a relative path from here)
var startDir string

// toRoot moves to the repository root (versionFile and the like are relative to it)
func toRoot() error {
	var err error
	if startDir, err = os.Getwd(); err != nil {
		return err
	}
	out, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		return fmt.Errorf("run this inside a git repository: %w", err)
	}
	return os.Chdir(strings.TrimSpace(string(out)))
}

// ---------------------------------------------------------------------------
// version

func cmdVersion(args []string) error {
	fl := flag.NewFlagSet("version", flag.ExitOnError)
	next := fl.Bool("next", false, "print the next version (patch +1 if tag v+current exists, otherwise the current one)")
	all := fl.Bool("all", false, "print the current version, tag status and where versionup goes")
	fl.Parse(args)
	v, err := currentVersion()
	if err != nil {
		return err
	}
	if *all {
		return printVersionAll(v)
	}
	if *next {
		if v, err = nextVersion(v); err != nil {
			return err
		}
	}
	fmt.Println(v)
	return nil
}

// printVersionAll prints the state of the current version and where versionup goes
func printVersionAll(v ver) error {
	tagged, err := tagExists(v)
	if err != nil {
		return err
	}
	next, err := nextVersion(v)
	if err != nil {
		return err
	}
	out, err := exec.Command("git", "tag", "--list", "v*", "--sort=-v:refname").Output()
	if err != nil {
		return err
	}
	last := "-"
	for _, t := range strings.Fields(string(out)) {
		if _, err := parseVer(t); err == nil {
			last = t
			break
		}
	}

	state := "unreleased"
	if tagged {
		state = "released"
	}
	fmt.Printf("current:          %s (%s)\n", v, state)
	fmt.Printf("released:        %s\n", last)
	fmt.Printf("versionup:        %s\n", next)
	fmt.Printf("versionup minor:  %s\n", v.addMinor())
	fmt.Printf("versionup major:  %s\n", v.addMajor())
	return nil
}

// ---------------------------------------------------------------------------
// versionup, sync

func cmdVersionup(args []string) error {
	fl := flag.NewFlagSet("versionup", flag.ExitOnError)
	fl.Parse(args)
	to, err := bumpAndCommit(fl.Arg(0))
	if err != nil {
		return err
	}
	if ciTags {
		fmt.Printf("tag: skipped (CI tags v%s; add the release label to the PR to release it)\n", to)
	} else {
		fmt.Printf("tag: skipped (deploy tags v%s after building and copying)\n", to)
	}
	return nil
}

// bumpAndCommit decides the version, applies the build info and commits only those files (no tag).
// arg is "", patch (patch +1 if released, otherwise keep the current version), minor, major or X.Y.Z
func bumpAndCommit(arg string) (ver, error) {
	// Stop if build-info files have uncommitted changes; they would be committed too
	files := existingBuildInfoFiles()
	if dirty := changedFiles(files); len(dirty) > 0 {
		msg := "build-info files have uncommitted changes. Commit or revert them first:\n  " + strings.Join(dirty, "\n  ")
		for _, f := range dirty {
			if strings.HasSuffix(f, "package-lock.json") {
				// npm install inside wails3 build can rewrite the lock (different npm versions, range resolution)
				msg += "\npackage-lock.json: commit it if the change is intended (npm audit fix etc.); if a build just rewrote it, revert with git checkout -- <path>"
				break
			}
		}
		return ver{}, errors.New(msg)
	}

	if ciTags {
		// CI creates the tags, so fetch them from GitHub first (otherwise a released version could be reused)
		if err := run("", "git", "fetch", "--tags", "--quiet"); err != nil {
			fmt.Fprintln(os.Stderr, "warning: git fetch --tags failed; deciding the version from local tags only")
		}
	}

	now, err := currentVersion()
	if err != nil {
		return ver{}, err
	}
	var to ver
	switch arg {
	case "", "patch":
		// Do not skip a version that has not been released yet (no tag)
		if to, err = nextVersion(now); err != nil {
			return ver{}, err
		}
	case "minor":
		to = now.addMinor()
	case "major":
		to = now.addMajor()
	default:
		if to, err = parseVer(arg); err != nil {
			return ver{}, err
		}
	}
	if exists, err := tagExists(to); err != nil {
		return ver{}, err
	} else if exists {
		return ver{}, fmt.Errorf("tag v%s already exists; give a version (go run ./_cmd/build.go versionup X.Y.Z)", to)
	}
	fmt.Printf("version: %s -> %s\n", now, to)

	if err := writeBuildInfo(to); err != nil {
		return ver{}, err
	}

	changed := changedFiles(files)
	if len(changed) == 0 {
		fmt.Println("build info: no changes")
		return to, nil
	}
	cmd := []string{"commit", "-m", fmt.Sprintf(commitMessage, repoName, to)}
	if commitTrailer != "" {
		cmd = append(cmd, "-m", commitTrailer)
	}
	cmd = append(cmd, "--")
	cmd = append(cmd, changed...)
	if err := run("", "git", cmd...); err != nil {
		return ver{}, err
	}
	return to, nil
}

func cmdSync(args []string) error {
	fl := flag.NewFlagSet("sync", flag.ExitOnError)
	fl.Parse(args)
	v, err := currentVersion()
	if err != nil {
		return err
	}
	fmt.Println("version:", v)
	return writeBuildInfo(v)
}

// writeBuildInfo copies the version to each file and regenerates the build info
func writeBuildInfo(v ver) error {
	// Write config.yml and package.json first and the version file last (a failure leaves no mismatch)
	type edit struct {
		path string
		rg   *regexp.Regexp
	}
	var edits []edit
	for _, a := range apps {
		edits = append(edits, edit{filepath.Join(a.Dir, "build", "config.yml"), configRg})
		if p := filepath.Join(a.Dir, "frontend", "package.json"); fileExists(p) {
			edits = append(edits, edit{p, packRg})
		}
	}
	outs := make([][]byte, len(edits))
	for i, e := range edits {
		out, err := replaceVersion(e.path, e.rg, v)
		if err != nil {
			return err
		}
		outs[i] = out
	}
	for i, e := range edits {
		if err := os.WriteFile(e.path, outs[i], 0644); err != nil {
			return err
		}
	}
	for _, a := range apps {
		p := filepath.Join(a.Dir, "version")
		if p != filepath.FromSlash(versionFile) && !fileExists(p) {
			continue
		}
		if err := os.WriteFile(p, []byte(v.String()+"\n"), 0644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(versionFile, []byte(v.String()+"\n"), 0644); err != nil {
		return err
	}

	for _, a := range apps {
		// Match package-lock.json to package.json. npm install --package-lock-only rewrites other lines
		// depending on the npm version (npm 10 drops libc), so only the two version lines are replaced
		if p := filepath.Join(a.Dir, "frontend", "package-lock.json"); fileExists(p) {
			if err := writeLockVersion(p, v); err != nil {
				return err
			}
		}
		// wails3 update build-assets may also regenerate other files under build/ (Taskfile.yml etc.),
		// so restore the files that were clean before and are not build info
		before := dirtySet(filepath.Join(a.Dir, "build"))
		if err := run(a.Dir, "wails3", "update", "build-assets",
			"-name", a.Product, "-binaryname", a.Name, "-config", "build/config.yml", "-dir", "build"); err != nil {
			return err
		}
		keep := map[string]bool{}
		for _, f := range buildInfoFiles {
			keep[filepath.ToSlash(filepath.Join(a.Dir, f))] = true
		}
		for f := range dirtySet(filepath.Join(a.Dir, "build")) {
			if before[f] || keep[f] {
				continue
			}
			fmt.Printf("restore: %s (rewritten by build-assets, but not build info)\n", f)
			if err := run("", "git", "checkout", "--", f); err != nil {
				return err
			}
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// check

func cmdCheck(args []string) error {
	v, err := currentVersion()
	if err != nil {
		return err
	}
	var ng []string
	for _, a := range apps {
		for _, f := range []string{
			"build/config.yml",
			"build/windows/info.json",
			"build/darwin/Info.plist",
			"build/linux/nfpm/nfpm.yaml",
			"frontend/package.json",
		} {
			p := filepath.Join(a.Dir, f)
			b, err := os.ReadFile(p)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			} else if err != nil {
				return err
			}
			if !strings.Contains(string(b), v.String()) {
				ng = append(ng, filepath.ToSlash(p))
			}
		}
	}
	if len(ng) > 0 {
		for _, p := range ng {
			// GitHub Actions marks the file
			fmt.Printf("::error file=%s::version %s is missing. Run go run ./_cmd/build.go sync locally (versionup to bump)\n", p, v)
		}
		return fmt.Errorf("build info does not match version (%s)", v)
	}
	fmt.Printf("check: ok(%s)\n", v)
	return nil
}

// ---------------------------------------------------------------------------
// install

func cmdInstall(args []string) error {
	fl := flag.NewFlagSet("install", flag.ExitOnError)
	only := fl.String("only", "", "only this app (app name)")
	dest := fl.String("dest", "", "destination (overrides DEPLOY_DEST in local.env)")
	model := fl.String("model", "", modelUsage)
	fl.Parse(args)

	targets, err := selectApps(*only)
	if err != nil {
		return err
	}
	if err := checkNotWorktree(); err != nil {
		return err
	}
	// Resolve every destination first (rather than finding a missing one after building)
	dests, err := resolveDests(targets, *dest)
	if err != nil {
		return err
	}
	v, err := currentVersion()
	if err != nil {
		return err
	}
	// LOCAL=true makes the display "next+Local" if the Taskfile supports it (ignored otherwise)
	if err := buildApps(targets, v, append(modelVars(*model), "LOCAL=true")...); err != nil {
		return err
	}
	return copyApps(targets, dests)
}

// cmdDeploy releases a repository without CI. After the same bump and commit as versionup,
// it builds every app without a label (wailsBuild), copies them, and finally tags v+version (does not push).
// A failure leaves no tag, so running it again without arguments retries the build with the same version
func cmdDeploy(args []string) error {
	fl := flag.NewFlagSet("deploy", flag.ExitOnError)
	dest := fl.String("dest", "", "destination (overrides DEPLOY_DEST in local.env)")
	model := fl.String("model", "", modelUsage)
	fl.Parse(args)
	// Allow flags after the version too, as in deploy minor -dest x
	arg := fl.Arg(0)
	if fl.NArg() > 1 {
		fl.Parse(fl.Args()[1:])
		if fl.NArg() > 0 {
			return fmt.Errorf("deploy: extra arguments: %s", strings.Join(fl.Args(), " "))
		}
	}

	if ciTags {
		return errors.New("CI creates the tags in this repository (ciTags = true). Use versionup to bump and install to install locally")
	}
	if err := checkNotWorktree(); err != nil {
		return err
	}
	// Stop on uncommitted changes so the tagged commit matches what is built
	if st, err := exec.Command("git", "status", "--porcelain", "--untracked-files=no").Output(); err != nil {
		return fmt.Errorf("git status: %w", err)
	} else if s := strings.TrimRight(string(st), "\n"); s != "" {
		return fmt.Errorf("there are uncommitted changes. Commit or revert them first (so the tagged commit matches the build):\n%s", s)
	}
	// The version is shared by all apps, so install them all (no -only)
	dests, err := resolveDests(apps, *dest)
	if err != nil {
		return err
	}

	to, err := bumpAndCommit(arg)
	if err != nil {
		return err
	}
	if err := buildApps(apps, to, modelVars(*model)...); err != nil {
		return err
	}
	if err := copyApps(apps, dests); err != nil {
		return err
	}
	if err := run("", "git", "tag", "v"+to.String()); err != nil {
		return err
	}
	fmt.Printf("deploy: v%s\n", to)
	// Report files rewritten by npm install inside wails3 build (the lock etc.; not committed)
	if st, err := exec.Command("git", "status", "--porcelain", "--untracked-files=no").Output(); err == nil && len(strings.TrimSpace(string(st))) > 0 {
		fmt.Fprintf(os.Stderr, "warning: the build rewrote files. If not intended, revert with git checkout -- <path>:\n%s", st)
	}
	return nil
}

// resolveDests picks each app's destination: -dest > DEPLOY_DEST_<NAME> > DEPLOY_DEST
func resolveDests(targets []App, dest string) (map[string]string, error) {
	env, envPath := loadLocalEnv()
	dests := map[string]string{}
	for _, a := range targets {
		d := dest
		if d == "" {
			d = env["DEPLOY_DEST_"+strings.ToUpper(strings.ReplaceAll(a.Name, "-", "_"))]
		}
		if d == "" {
			d = env["DEPLOY_DEST"]
		}
		if d == "" {
			where := "_cmd/local.env"
			if envPath != "" {
				where = envPath
			}
			return nil, fmt.Errorf("no destination. Write DEPLOY_DEST=<dir> in %s or pass -dest", where)
		}
		dests[a.Name] = d
	}
	return dests, nil
}

const modelUsage = "copy this distribution model to _cmd/ikkyoku/model before embedding it (path from the root; use /)"

// modelVars は、焼き込むモデルを入れ替えるときに build:embed へ渡す変数（ikkyoku:）。
// タスクは _cmd/ikkyoku で動くので絶対パスにする。\ はタスクのシェルに食われるので / にそろえる
func modelVars(dir string) []string {
	if dir == "" {
		return nil
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return []string{"MODEL_DIR=" + filepath.ToSlash(dir)}
}

// wailsBuild は 1 つのアプリをビルドする（ikkyoku: BuildTask があればそのタスク、無ければ wails3 build）
func wailsBuild(a App, vars ...string) error {
	args := []string{"build"}
	if a.BuildTask != "" {
		args = []string{"task", a.BuildTask}
	}
	return run(a.Dir, "wails3", append(args, vars...)...)
}

// buildApps builds each app (wailsBuild, plus vars) and its Extras
func buildApps(targets []App, v ver, vars ...string) error {
	for _, a := range targets {
		if err := wailsBuild(a, vars...); err != nil {
			return err
		}
		if err := buildExtras(a, v, false); err != nil {
			return err
		}
	}
	return nil
}

// copyApps stops running apps and copies each app's bin/ to its destination
func copyApps(targets []App, dests map[string]string) error {
	for _, a := range targets {
		stopApp(a.Name)
		for _, e := range a.Extras {
			stopApp(e.Name)
		}
		d := dests[a.Name]
		fmt.Printf("copy: %s/bin -> %s\n", a.Dir, d)
		if err := copyDir(filepath.Join(a.Dir, "bin"), d, shipFiles(a)); err != nil {
			return err
		}
	}
	return nil
}

// stopApp ends a running exe (a running exe cannot be overwritten). Not running is not an error
func stopApp(name string) {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("taskkill", "/F", "/IM", name+".exe")
	} else {
		cmd = exec.Command("pkill", "-x", name)
	}
	if cmd.Run() == nil {
		fmt.Println("stop:", name)
	}
}

// ---------------------------------------------------------------------------
// dist

func cmdDist(args []string) error {
	fl := flag.NewFlagSet("dist", flag.ExitOnError)
	model := fl.String("model", "", modelUsage)
	fl.Parse(args)
	if err := checkNotWorktree(); err != nil {
		return err
	}

	v, err := currentVersion()
	if err != nil {
		return err
	}
	// ikkyoku: 長いビルドの前に、焼き込む予定のモデルを確かめる（ビルドの後に、焼き込んだものをもう一度見る）
	if runtime.GOOS != "darwin" {
		for _, a := range apps {
			dir := a.ModelDir
			if dir == "" {
				continue
			}
			if *model != "" {
				dir = *model
			}
			if err := checkPublicModel(dir); err != nil {
				return err
			}
		}
	}
	if err := os.MkdirAll("dist", 0755); err != nil {
		return err
	}
	for _, a := range apps {
		mac := runtime.GOOS == "darwin"
		switch {
		case mac && a.MacTask != "":
			err = run(a.Dir, "wails3", "task", a.MacTask)
		case mac:
			err = run(a.Dir, "wails3", "package")
		default:
			if err = wailsBuild(a, modelVars(*model)...); err == nil && a.ModelDir != "" {
				err = checkEmbeddedModel(a)
			}
		}
		if err != nil {
			return err
		}
		universal := mac && a.MacUniversal
		if err := buildExtras(a, v, universal); err != nil {
			return err
		}

		arch := runtime.GOARCH
		if universal {
			arch = "universal"
		}
		name := repoName
		if len(apps) > 1 {
			name = a.Name
		}
		zipPath := filepath.Join("dist", fmt.Sprintf("%s-%s_%s_%s.zip", name, v, runtime.GOOS, arch))
		bin := filepath.Join(a.Dir, "bin")
		docs, err := writeLicenses(a)
		if err != nil {
			return err
		}
		defer os.RemoveAll(docs)
		if mac {
			// ditto keeps the .app's extended attributes, symlinks and signature.
			// Only the .app and Extras go in (bin/ also holds the bare exe from before packaging)
			if err := zipMac(bin, a, zipPath, docs); err != nil {
				return err
			}
		} else if err := zipDir(bin, zipPath, shipFiles(a), docs); err != nil {
			return err
		}
		fmt.Println("dist:", zipPath)
	}
	return nil
}

// ---------------------------------------------------------------------------
// ikkyoku: 焼き込むモデル（ModelDir。手元のモデル）を写す・確かめる
//
// 手元のモデルを作るのは suteme（go run ./_cmd/suteme-training -export -gzip -out <ModelDir>）で、ここからは呼ばない。
// ⚠️ **ビルドは手元をそのまま焼き込む。suteme は見ない**（何が焼き込まれるかを、ビルドした瞬間の suteme の状態で決めない）。
// 手元を入れ替えるのは、suteme で書き出したときと、-use（build:embed の MODEL_DIR・install などの -model）のときだけ。
//
// 2027-01-02 に build/model.ps1 から移した（powershell の無い macOS・Linux で install が止まっていた）。

// modelPatterns は配布モデルのファイル（suteme の配布用の書き出し）。版は名前に入っている（training_data_v11 など）
var modelPatterns = []string{"training_data_v*.bin", "training_data_v*.bin.gz", "strip_data_v*.bin", "strip_data_v*.bin.gz", "export.json"}

func cmdModel(args []string) error {
	fl := flag.NewFlagSet("model", flag.ExitOnError)
	use := fl.String("use", "", "copy this distribution model to the model folder first (path from where you call this)")
	fl.Parse(args)
	if fl.NArg() > 0 {
		return fmt.Errorf("model: extra arguments: %s", strings.Join(fl.Args(), " "))
	}
	for _, a := range apps {
		if a.ModelDir == "" {
			continue
		}
		if *use != "" {
			src := *use
			if !filepath.IsAbs(src) {
				src = filepath.Join(startDir, src)
			}
			if err := useModel(src, a.ModelDir); err != nil {
				return err
			}
		}
		if err := printModel(a.ModelDir); err != nil {
			return err
		}
	}
	return nil
}

// modelFiles は dir にある配布モデルのファイル名を返す。学習データが無ければ空（モデルとして使えない）
func modelFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	var files []string
	trained := false
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		for _, p := range modelPatterns {
			if ok, _ := filepath.Match(p, e.Name()); ok {
				files = append(files, e.Name())
				trained = trained || strings.HasPrefix(e.Name(), "training_data_v")
				break
			}
		}
	}
	if !trained {
		return nil, nil
	}
	return files, nil
}

// useModel は配布モデル src を手元（dst）に写す。
//
// ⚠️ **手元を空にしてから写すこと。** 前のモデルのファイルが残ると、別のモデルの判定器や版違いの学習データが混ざる
// （駒種の推論器と盤の縁の判定器は 1 組。recognize/predictor.go）。手元は git の外で、置くのは配布モデルだけなので消してよい
func useModel(src, dst string) error {
	files, err := modelFiles(src)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf(`no distribution model in %s
A distribution model is a folder exported by suteme (training_data_v*.bin(.gz), strip_data_v*.bin(.gz), export.json)`, filepath.ToSlash(src))
	}
	if err := os.MkdirAll(dst, 0755); err != nil {
		return err
	}
	// ⚠️ 手元そのものを指されたら写さない（空にした時点で、写す元も消える）
	si, err := os.Stat(src)
	if err != nil {
		return err
	}
	di, err := os.Stat(dst)
	if err != nil {
		return err
	}
	if os.SameFile(si, di) {
		return nil
	}
	old, err := os.ReadDir(dst)
	if err != nil {
		return err
	}
	for _, e := range old {
		if e.IsDir() {
			continue
		}
		if err := os.Remove(filepath.Join(dst, e.Name())); err != nil {
			return err
		}
	}
	for _, f := range files {
		if err := copyFile(filepath.Join(src, f), filepath.Join(dst, f)); err != nil {
			return err
		}
	}
	fmt.Printf("model: copied %s -> %s\n", filepath.ToSlash(src), dst)
	return nil
}

// printModel は手元（dir）の何を焼き込むかを出す。無ければ、作り方を添えてエラーにする
func printModel(dir string) error {
	files, err := modelFiles(dir)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf(`no model to embed in %s
Export one with suteme:
%s
or embed a distribution model you already have (the published one: go run ./_cmd/build.go fetchmodel <dir>):
  go run ./_cmd/build.go install -model <dir>   (also dist -model; wails3 task build:embed MODEL_DIR=<dir>)`, dir, exportHint(dir))
	}
	desc := "no export.json"
	if b, err := os.ReadFile(filepath.Join(dir, "export.json")); err == nil {
		var info struct {
			Date    time.Time `json:"date"`
			Samples int       `json:"samples"`
		}
		if err := json.Unmarshal(b, &info); err != nil {
			desc = "export.json cannot be read"
		} else {
			desc = fmt.Sprintf("exported %s, %d samples", info.Date.Local().Format("2006-01-02 15:04"), info.Samples)
		}
	}
	fmt.Printf("model to embed: %s\n  %s: %s\nto make it again (after more training):\n%s\n", desc, dir, strings.Join(files, " / "), exportHint(dir))
	return nil
}

// exportHint は suteme で手元のモデルを作るコマンドを返す（隣の suteme を見つけられれば、そのまま貼れる形で）。
// ⚠️ **スラッシュで出す**（Git Bash に貼ると \ が消え、suteme の中に変な名前のフォルダができる）
func exportHint(dir string) string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	cd := "cd <suteme repository>"
	// 隣か、worktree（<ikkyoku>/.claude/worktrees/<名前>）から見たワークスペース
	for _, up := range []string{"../suteme", "../../../../suteme"} {
		if _, err := os.Stat(filepath.Join(up, "go.mod")); err != nil {
			continue
		}
		if p, err := filepath.Abs(up); err == nil {
			cd = fmt.Sprintf("cd %q", filepath.ToSlash(p))
			break
		}
	}
	return fmt.Sprintf("  %s\n  go run ./_cmd/suteme-training -export -gzip -out %q", cd, filepath.ToSlash(abs))
}

// ---------------------------------------------------------------------------
// ikkyoku: 公開する exe に焼き込むモデルの確認
//
// モデル（学習データ）を配ることは、元にした盤の画像を配ることとほぼ同じ（suteme の _docs/starter-model.md）。
// 手元のモデルは中継やゲームの画面から作ったものなので、公開する zip（dist）には描いた盤だけのものしか入れない。
// install・deploy は自分のマシンに入れるだけなので確かめない。

// drawnSource は、描いた盤だけから作ったモデルの記録（export.json の source）に suteme が書く印
const drawnSource = "synth"

func cmdCheckModel(args []string) error {
	if len(args) > 1 {
		return errors.New("checkmodel: only one directory")
	}
	if len(args) == 1 {
		return checkPublicModel(args[0])
	}
	for _, a := range apps {
		if a.ModelDir != "" {
			if err := checkPublicModel(a.ModelDir); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkPublicModel は dir のモデルが公開してよいもの（描いた盤だけ）か確かめる。
// ⚠️ **記録に無いファイルが 1 つでもあれば止める。** go:embed はフォルダごと埋め込むので、
// 残っていた前のモデルなども exe に入る
func checkPublicModel(dir string) error {
	bad := func(format string, args ...any) error {
		return fmt.Errorf(`this model must not be published: %s
  %s
A public build may embed only a model made from drawn boards:
  go run ./_cmd/build.go fetchmodel <dir>   (the published one; or make one with suteme: go run ./_cmd/build.go starter)
  go run ./_cmd/build.go dist -model <dir>`, filepath.ToSlash(dir), fmt.Sprintf(format, args...))
	}
	b, err := os.ReadFile(filepath.Join(dir, "export.json"))
	if err != nil {
		return bad("no record of where it came from: %v", err)
	}
	var info struct {
		Source  string   `json:"source"`
		Samples int      `json:"samples"`
		Files   []string `json:"files"`
	}
	if err := json.Unmarshal(b, &info); err != nil {
		return bad("export.json is broken: %v", err)
	}
	if info.Source != drawnSource {
		return bad("export.json does not say it is made only of drawn boards (source is %q, want %q)", info.Source, drawnSource)
	}
	if len(info.Files) == 0 {
		return bad("export.json lists no files")
	}
	listed := map[string]bool{"export.json": true}
	for _, f := range info.Files {
		listed[f] = true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !listed[e.Name()] {
			return bad("%s is not listed in export.json", e.Name())
		}
		delete(listed, e.Name())
	}
	for f := range listed {
		return bad("%s is listed in export.json but missing", f)
	}
	fmt.Printf("model: made only of drawn boards (%d samples): %s\n", info.Samples, filepath.ToSlash(dir))
	return nil
}

// starterFile は、公開する exe に焼き込む入門用モデルの番号と、中のファイルの SHA-256
const starterFile = "_cmd/starter-model.txt"

// cmdFetchModel は、suteme が公開している入門用モデルを取ってきて dir に置く（dist -model に渡す）。
//
// 番号だけでなく中身も決めておくのは、同じコミットからいつ作っても同じ exe になるようにするため
// （公開ページの zip はあとから差し替えられる）。dir は無いか空であること（ほかのモデルと混ぜない）
func cmdFetchModel(args []string) error {
	fl := flag.NewFlagSet("fetchmodel", flag.ExitOnError)
	local := fl.String("zip", "", "use this zip instead of downloading it (to try a model before it is published)")
	fl.Parse(args)
	if fl.NArg() != 1 {
		return errors.New("fetchmodel: give one directory to put the model in")
	}
	dir := fl.Arg(0)
	if entries, err := os.ReadDir(dir); err == nil && len(entries) > 0 {
		return fmt.Errorf("fetchmodel: %s is not empty", filepath.ToSlash(dir))
	}
	version, sums, err := readStarterFile()
	if err != nil {
		return err
	}

	var data []byte
	if *local != "" {
		data, err = os.ReadFile(*local)
	} else {
		url := fmt.Sprintf("https://github.com/ShinteLab/suteme/releases/download/starter-v%[1]d/suteme-starter-%[1]d.zip", version)
		fmt.Println("model:", url)
		data, err = download(url)
	}
	if err != nil {
		return fmt.Errorf("starter model %d: %w (is it published? a draft release cannot be downloaded)", version, err)
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("starter model %d: %w", version, err)
	}
	// 確かめ終わるまで dir には書かない
	files := map[string][]byte{}
	for _, name := range append([]string{"export.json"}, sortedKeys(sums)...) {
		b, err := fs.ReadFile(zr, "starter/"+name)
		if err != nil {
			return fmt.Errorf("starter model %d: %w", version, err)
		}
		sum := sha256.Sum256(b)
		if want, ok := sums[name]; ok && hex.EncodeToString(sum[:]) != want {
			return fmt.Errorf("starter model %d: %s is not the file listed in %s (sha256 %x, want %s)", version, name, starterFile, sum, want)
		}
		files[name] = b
	}
	var info struct{ Version int }
	if err := json.Unmarshal(files["export.json"], &info); err != nil {
		return fmt.Errorf("starter model %d: export.json: %w", version, err)
	}
	if info.Version != version {
		return fmt.Errorf("starter model: export.json says version %d, want %d", info.Version, version)
	}

	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0644); err != nil {
			return err
		}
	}
	fmt.Printf("model: starter model %d\n", version)
	return checkPublicModel(dir)
}

// readStarterFile は starterFile の番号と、ファイル名 → SHA-256 を読む
func readStarterFile() (int, map[string]string, error) {
	b, err := os.ReadFile(starterFile)
	if err != nil {
		return 0, nil, err
	}
	version, sums := 0, map[string]string{}
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if len(f) != 2 {
			return 0, nil, fmt.Errorf("%s: unexpected line: %q", starterFile, line)
		}
		if f[0] == "version" {
			if version, err = strconv.Atoi(f[1]); err != nil {
				return 0, nil, fmt.Errorf("%s: %w", starterFile, err)
			}
			continue
		}
		sums[f[1]] = f[0]
	}
	if version < 1 || len(sums) == 0 {
		return 0, nil, fmt.Errorf("%s: needs a version and at least one file", starterFile)
	}
	return version, sums, nil
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// download は url の中身を取ってくる。途切れることがあるので 3 回まで試す
func download(url string) ([]byte, error) {
	c := http.Client{Timeout: 5 * time.Minute}
	get := func() ([]byte, error) {
		res, err := c.Get(url)
		if err != nil {
			return nil, err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, errors.New(res.Status)
		}
		return io.ReadAll(res.Body)
	}
	var last error
	for i := range 3 {
		time.Sleep(time.Duration(i) * 2 * time.Second)
		b, err := get()
		if err == nil {
			return b, nil
		}
		last = err
	}
	return nil, last
}

// checkEmbeddedModel は、できた exe に焼き込まれたモデルを確かめる。
//
// ビルドの前に見たものと焼き込まれたものは同じとは限らない（-model は途中で ModelDir へ写す）ので、
// ModelDir をもう一度確かめ、その中身がそのまま exe に入っているか、認識器として読めるかまで見る。
func checkEmbeddedModel(a App) error {
	if err := checkPublicModel(a.ModelDir); err != nil {
		return err
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	exePath := filepath.Join(a.Dir, "bin", a.Name+ext)
	exe, err := os.ReadFile(exePath)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(a.ModelDir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(a.ModelDir, e.Name()))
		if err != nil {
			return err
		}
		if !bytes.Contains(exe, b) { // go:embed は中身をそのまま置く
			return fmt.Errorf("%s does not contain %s/%s. The model changed during the build, or it was not embedded", exePath, a.ModelDir, e.Name())
		}
	}
	return run(a.Dir, "go", "test", "-count=1", "-tags", "embedmodel", "-run", "^TestEmbeddedModel$", ".")
}

// writeLicenses は zip に入れる LICENSE.txt と THIRD_PARTY_LICENSES.txt を一時フォルダに書く（呼んだ側が消す）。
// ⚠️ **ビルドの後に呼ぶ**（何が入っているかは、できた exe から読む）。表記の無いものが入っていれば止まる
func writeLicenses(a App) (string, error) {
	if a.Licenses == "" {
		return "", nil
	}
	dir, err := os.MkdirTemp("", "licenses-")
	if err != nil {
		return "", err
	}
	// Windows でダブルクリックして開けるよう .txt を付ける
	if err = copyFile("LICENSE", filepath.Join(dir, "LICENSE.txt")); err == nil {
		err = run("", "go", "run", "./"+a.Licenses, "-app", a.Dir, "-out", filepath.Join(dir, "THIRD_PARTY_LICENSES.txt"))
	}
	if err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}

// zipMac puts the .app and Extras in the zip (ikkyoku: docs が空でなければ、その中のファイルも)
func zipMac(bin string, a App, zipPath, docs string) error {
	stage, err := os.MkdirTemp("", "dist-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	entries, err := os.ReadDir(bin)
	if err != nil {
		return err
	}
	extras := map[string]bool{}
	for _, e := range a.Extras {
		extras[e.Name] = true
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".app") || extras[e.Name()] {
			if err := run("", "ditto", filepath.Join(bin, e.Name()), filepath.Join(stage, e.Name())); err != nil {
				return err
			}
		}
	}
	if docs != "" {
		if err := run("", "ditto", docs, stage); err != nil {
			return err
		}
	}
	return run("", "ditto", "-c", "-k", "--sequesterRsrc", stage, zipPath)
}

// shipFiles は bin/ から出すファイルの名前（ikkyoku: ExeOnly でなければ nil = 全部）
func shipFiles(a App) map[string]bool {
	if !a.ExeOnly {
		return nil
	}
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".exe"
	}
	files := map[string]bool{a.Name + ext: true}
	for _, e := range a.Extras {
		files[e.Name+ext] = true
	}
	return files
}

// zipDir zips the contents of dir without the parent folder (ikkyoku: only が nil でなければ、その名前のファイルだけ。docs が空でなければ、その中のファイルも全部)
func zipDir(dir, zipPath string, only map[string]bool, docs string) error {
	if err := checkShipFiles(dir, only); err != nil {
		return err
	}
	f, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	if err = addToZip(zw, dir, only); err == nil && docs != "" {
		err = addToZip(zw, docs, nil)
	}
	if err != nil {
		zw.Close()
		return err
	}
	return zw.Close()
}

func addToZip(zw *zip.Writer, dir string, only map[string]bool) error {
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		if only != nil && !only[rel] {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		h, err := zip.FileInfoHeader(info)
		if err != nil {
			return err
		}
		h.Name = filepath.ToSlash(rel)
		h.Method = zip.Deflate
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		src, err := os.Open(p)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(w, src)
		return err
	})
}

// buildExtras builds the non-Wails executables into the app's bin/
func buildExtras(a App, v ver, universal bool) error {
	bin := filepath.Join(a.Dir, "bin")
	for _, e := range a.Extras {
		ldflags := "-s -w"
		if e.VersionVar != "" {
			ldflags += " -X " + e.VersionVar + "=" + v.String()
		}
		build := func(goarch, out string) error {
			cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags", ldflags, "-o", out, e.Pkg)
			cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
			if goarch != "" {
				cmd.Env = append(cmd.Env, "GOARCH="+goarch)
			}
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			fmt.Println(">", strings.Join(cmd.Args, " "))
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("go build %s: %w", e.Pkg, err)
			}
			return nil
		}
		out := filepath.Join(bin, e.Name)
		if runtime.GOOS == "windows" {
			out += ".exe"
		}
		if !universal {
			if err := build("", out); err != nil {
				return err
			}
			continue
		}
		// universal: join arm64 and amd64 with lipo. Joining drops the signature, so sign ad hoc again
		// (an unsigned arm64 executable does not start)
		if err := build("arm64", out+"-arm64"); err != nil {
			return err
		}
		if err := build("amd64", out+"-amd64"); err != nil {
			return err
		}
		if err := run("", "lipo", "-create", "-output", out, out+"-arm64", out+"-amd64"); err != nil {
			return err
		}
		os.Remove(out + "-arm64")
		os.Remove(out + "-amd64")
		if err := run("", "codesign", "--force", "--sign", "-", out); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------
// audit

// cmdAudit runs npm audit fix in every app's frontend and commits only the changed package.json and package-lock.json.
// Remaining args go to npm as is (e.g. audit --force). npm audit fix exits non-zero when vulnerabilities remain, but this continues to the commit
func cmdAudit(args []string) error {
	fl := flag.NewFlagSet("audit", flag.ExitOnError)
	check := fl.Bool("check", false, "only run npm audit (changes nothing)")
	fl.Parse(args)

	var fronts, files []string
	for _, a := range apps {
		dir := filepath.Join(a.Dir, "frontend")
		if !fileExists(filepath.Join(dir, "package.json")) {
			continue
		}
		fronts = append(fronts, dir)
		for _, f := range []string{"package.json", "package-lock.json"} {
			if p := filepath.ToSlash(filepath.Join(dir, f)); fileExists(p) {
				files = append(files, p)
			}
		}
	}
	if len(fronts) == 0 {
		return errors.New("no app has frontend/package.json")
	}

	if *check {
		for _, dir := range fronts {
			// Exits non-zero when there are vulnerabilities, so not an error
			if err := run(dir, "npm", append([]string{"audit"}, fl.Args()...)...); err != nil {
				fmt.Println("(vulnerabilities found)")
			}
		}
		return nil
	}

	if err := checkNotWorktree(); err != nil {
		return err
	}
	// Do not mix earlier changes (a lock rewritten by a build etc.) into the audit commit
	if dirty := changedFiles(files); len(dirty) > 0 {
		return fmt.Errorf("package.json / package-lock.json have uncommitted changes. Commit them or revert with git checkout -- <path>:\n  %s", strings.Join(dirty, "\n  "))
	}

	for _, dir := range fronts {
		if err := run(dir, "npm", append([]string{"audit", "fix"}, fl.Args()...)...); err != nil {
			fmt.Fprintf(os.Stderr, "warning: %s: vulnerabilities remain that cannot be fixed (check with npm audit)\n", dir)
		}
	}

	changed := changedFiles(files)
	if len(changed) == 0 {
		fmt.Println("audit: no changes")
		return nil
	}
	cmd := []string{"commit", "-m", "chore: npm audit fix"}
	if commitTrailer != "" {
		cmd = append(cmd, "-m", commitTrailer)
	}
	cmd = append(cmd, "--")
	cmd = append(cmd, changed...)
	return run("", "git", cmd...)
}

// ---------------------------------------------------------------------------
// ldflags (called by build/<OS>/Taskfile.yml; shows "next+DEV" / "next+Local". The label's spelling comes from -label in the Taskfile)

func cmdLdflags(args []string) error {
	fl := flag.NewFlagSet("ldflags", flag.ExitOnError)
	next := fl.Bool("next", false, "embed the next version")
	label := fl.String("label", "", "label appended after + (DEV / Local)")
	commit := fl.Bool("commit", false, "embed the built commit")
	fl.Parse(args)

	var flags []string
	if *next {
		v, err := currentVersion()
		if err != nil {
			return err
		}
		if v, err = nextVersion(v); err != nil {
			return err
		}
		flags = append(flags, "-X main.buildVersion="+v.String())
	}
	if *label != "" {
		flags = append(flags, "-X main.buildLabel="+*label)
	}
	if *commit {
		if out, err := exec.Command("git", "rev-parse", "--short", "HEAD").Output(); err == nil {
			id := strings.TrimSpace(string(out))
			if st, err := exec.Command("git", "status", "--porcelain", "--untracked-files=no").Output(); err == nil && len(strings.TrimSpace(string(st))) > 0 {
				id += "-dirty"
			}
			flags = append(flags, "-X main.buildCommit="+id)
		}
	}
	fmt.Print(strings.Join(flags, " "))
	return nil
}

// ---------------------------------------------------------------------------
// version

type ver struct{ major, minor, patch int }

func (v ver) String() string { return fmt.Sprintf("%d.%d.%d", v.major, v.minor, v.patch) }
func (v ver) addPatch() ver  { return ver{v.major, v.minor, v.patch + 1} }
func (v ver) addMinor() ver  { return ver{v.major, v.minor + 1, 0} }
func (v ver) addMajor() ver  { return ver{v.major + 1, 0, 0} }

func parseVer(s string) (ver, error) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return ver{}, fmt.Errorf("version must be X.Y.Z: %q", s)
	}
	var n [3]int
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil || x < 0 {
			return ver{}, fmt.Errorf("version must be X.Y.Z: %q", s)
		}
		n[i] = x
	}
	return ver{n[0], n[1], n[2]}, nil
}

func currentVersion() (ver, error) {
	b, err := os.ReadFile(versionFile)
	if err != nil {
		return ver{}, err
	}
	v, err := parseVer(string(b))
	if err != nil {
		return ver{}, fmt.Errorf("%s: %w", versionFile, err)
	}
	return v, nil
}

// nextVersion returns patch +1 if tag v+current exists (= released), otherwise the current version
func nextVersion(now ver) (ver, error) {
	exists, err := tagExists(now)
	if err != nil || !exists {
		return now, err
	}
	return now.addPatch(), nil
}

func tagExists(v ver) (bool, error) {
	tag := "v" + v.String()
	out, err := exec.Command("git", "tag", "--list", tag).Output()
	if err != nil {
		return false, fmt.Errorf("git tag --list %s: %w", tag, err)
	}
	return strings.TrimSpace(string(out)) == tag, nil
}

// Replaces only the value, keeping indentation, trailing comments and line endings.
// Lines must start with whitespace only, so the commented-out version: line in config.yml (the ios example) never matches
var (
	configRg = regexp.MustCompile(`^(\s*version:\s*")[0-9]+\.[0-9]+\.[0-9]+(".*)$`)
	packRg   = regexp.MustCompile(`^(\s*"version":\s*")[0-9]+\.[0-9]+\.[0-9]+(".*)$`)
)

// replaceVersion replaces only the first matching line
func replaceVersion(path string, rg *regexp.Regexp, v ver) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	lines := strings.SplitAfter(string(data), "\n")
	for i, line := range lines {
		body := strings.TrimRight(line, "\r\n")
		if !rg.MatchString(body) {
			continue
		}
		lines[i] = rg.ReplaceAllString(body, "${1}"+v.String()+"${2}") + line[len(body):]
		return []byte(strings.Join(lines, "")), nil
	}
	return nil, fmt.Errorf("no version line: %s", path)
}

// writeLockVersion rewrites the versions in package-lock.json (the top "version" and packages[""] "version")
func writeLockVersion(path string, v ver) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	lines := strings.SplitAfter(string(data), "\n")
	top := regexp.MustCompile(`^(  "version":\s*")[^"]*(".*)$`)
	root := regexp.MustCompile(`^(      "version":\s*")[^"]*(".*)$`)
	doneTop, inRoot, doneRoot := false, false, false
	for i, line := range lines {
		body := strings.TrimRight(line, "\r\n")
		eol := line[len(body):]
		switch {
		case !doneTop && top.MatchString(body):
			lines[i] = top.ReplaceAllString(body, "${1}"+v.String()+"${2}") + eol
			doneTop = true
		case strings.TrimSpace(body) == `"": {`:
			inRoot = true
		case inRoot && !doneRoot && root.MatchString(body):
			lines[i] = root.ReplaceAllString(body, "${1}"+v.String()+"${2}") + eol
			doneRoot = true
		case inRoot && strings.HasPrefix(body, "    }"):
			inRoot = false
		}
	}
	if !doneTop || !doneRoot {
		return fmt.Errorf("no version line: %s", path)
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "")), 0644)
}

// ---------------------------------------------------------------------------
// local.env

// loadLocalEnv reads _cmd/local.env, falling back to the main checkout's (the worktree's origin)
func loadLocalEnv() (map[string]string, string) {
	env := map[string]string{}
	paths := []string{filepath.Join("_cmd", "local.env")}
	if out, err := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-common-dir").Output(); err == nil {
		main := filepath.Dir(strings.TrimSpace(string(out)))
		paths = append(paths, filepath.Join(main, "_cmd", "local.env"))
	}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			k, val, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			env[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(val), `"'`)
		}
		return env, p
	}
	return env, ""
}

// ---------------------------------------------------------------------------
// helpers

// checkNotWorktree stops in a git worktree (a working tree other than the main one).
// In a worktree, git-dir (.git/worktrees/<name>) and git-common-dir (.git) differ
func checkNotWorktree() error {
	if worktreeBuild {
		return nil
	}
	path := func(flag string) (string, error) {
		out, err := exec.Command("git", "rev-parse", "--path-format=absolute", flag).Output()
		if err != nil {
			return "", fmt.Errorf("git rev-parse %s: %w", flag, err)
		}
		return filepath.Clean(strings.TrimSpace(string(out))), nil
	}
	gitDir, err := path("--git-dir")
	if err != nil {
		return err
	}
	commonDir, err := path("--git-common-dir")
	if err != nil {
		return err
	}
	if !strings.EqualFold(gitDir, commonDir) {
		return errors.New("not run in a worktree (wails3 build and npm break the node_modules junction). Run it in the main checkout (or set worktreeBuild to true in build.go)")
	}
	return nil
}

func selectApps(only string) ([]App, error) {
	if only == "" {
		return apps, nil
	}
	var names []string
	for _, a := range apps {
		if a.Name == only {
			return []App{a}, nil
		}
		names = append(names, a.Name)
	}
	return nil, fmt.Errorf("-only %s: no such app (%s)", only, strings.Join(names, " / "))
}

// run runs a command and streams its output. An empty dir means the root
func run(dir, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	fmt.Println(">", name, strings.Join(args, " "))
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %s: %w", name, strings.Join(args, " "), err)
	}
	return nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// existingBuildInfoFiles are the build-info files of all apps that exist (relative to the root)
func existingBuildInfoFiles() []string {
	var files []string
	for _, a := range apps {
		for _, f := range buildInfoFiles {
			p := filepath.ToSlash(filepath.Join(a.Dir, f))
			if fileExists(p) {
				files = append(files, p)
			}
		}
	}
	return files
}

// changedFiles are the files with uncommitted changes
func changedFiles(files []string) []string {
	if len(files) == 0 {
		return nil
	}
	out, err := exec.Command("git", append([]string{"diff", "--name-only", "HEAD", "--"}, files...)...).Output()
	if err != nil {
		return nil
	}
	var changed []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l != "" {
			changed = append(changed, l)
		}
	}
	return changed
}

// dirtySet are the tracked files under dir with uncommitted changes (relative to the root)
func dirtySet(dir string) map[string]bool {
	set := map[string]bool{}
	out, err := exec.Command("git", "diff", "--name-only", "HEAD", "--", filepath.ToSlash(dir)).Output()
	if err != nil {
		return set
	}
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l != "" {
			set[l] = true
		}
	}
	return set
}

// checkShipFiles は、出すはずのファイルが揃っているか見る（ikkyoku:）
func checkShipFiles(dir string, only map[string]bool) error {
	for name := range only {
		if p := filepath.Join(dir, name); !fileExists(p) {
			return fmt.Errorf("%s does not exist (the build produced nothing)", p)
		}
	}
	return nil
}

// copyDir copies the contents of src over dst (ikkyoku: only が nil でなければ、その名前のファイルだけ)
func copyDir(src, dst string, only map[string]bool) error {
	if _, err := os.Stat(src); err != nil {
		return fmt.Errorf("%s does not exist (the build produced nothing)", src)
	}
	if err := checkShipFiles(src, only); err != nil {
		return err
	}
	var files []string
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return err
	}
	sort.Strings(files)
	for _, p := range files {
		rel, _ := filepath.Rel(src, p)
		if only != nil && !only[rel] {
			continue
		}
		to := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(to), 0755); err != nil {
			return err
		}
		if err := copyFile(p, to); err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
