package app

// 録画した中継の動画を、中継セッションの 1 周（`followOnce`）にそのまま流す（2026-12-07）。
//
// **追従の誤りを、録画とログを残していなかった実機の回から手元で再現するためのもの。** ふだんの
// `go test ./...` では飛ばす（環境変数 IKKYOKU_REPLAY が無ければ Skip）。
//
//	IKKYOKU_REPLAY=<動画>              必須。ffmpeg で読む（PATH に要る）
//	IKKYOKU_REPLAY_MODEL=<学習データ>   必須。認識器（`recognize.LoadDir`。ログの「認識器を読み込みました」の source）
//	IKKYOKU_REPLAY_FROM / _TO=<秒>      動画のどこからどこまで流すか（既定は頭から終わりまで）
//	IKKYOKU_REPLAY_REGION=x,y,w,h       枠（既定は動画の全体）
//	IKKYOKU_REPLAY_MOVES=<usi ...>      平手から FROM の時点までの手順（空白区切り。そこから追う）
//	IKKYOKU_REPLAY_TRUTH=<usi ...>      正しい手順（平手から）。食い違う手を足したら、人が直したのと同じく
//	                                    正しい手に直して追い直す（ログに「食い違いました」）
//	IKKYOKU_REPLAY_LOG=<ディレクトリ>   追従のログ（ikkyoku-follow_<日付>.log）の置き場所（既定は一時ディレクトリ）
//
// ⚠️ **時刻は動画の中の時刻で進める**（1 周ごとに「次の 1 周までの間」と、その周にかかった時間だけ進む）。
// 実機より速く回せるが、1 周の段取りは `followOnce` そのもの。

import (
	"bufio"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ShinteLab/ikkyoku"
	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/recognize"
)

// replayVideo は ffmpeg が流す生の画素を 1 コマずつ読む。
type replayVideo struct {
	cmd    *exec.Cmd
	r      *bufio.Reader
	w, h   int
	fps    float64
	start  float64
	n      int // 読んだコマの数
	cur    *image.RGBA
	failed error
}

func openReplayVideo(t *testing.T, path string, from, to float64) *replayVideo {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "v:0", "-show_entries",
		"stream=width,height,r_frame_rate", "-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatalf("ffprobe: %v", err)
	}
	parts := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(parts) < 3 {
		t.Fatalf("ffprobe の答えが読めません: %q", out)
	}
	w, _ := strconv.Atoi(parts[0])
	h, _ := strconv.Atoi(parts[1])
	fps := 30.0
	if a, b, ok := strings.Cut(parts[2], "/"); ok {
		n, _ := strconv.ParseFloat(a, 64)
		d, _ := strconv.ParseFloat(b, 64)
		if d > 0 {
			fps = n / d
		}
	}
	args := []string{"-v", "error", "-ss", fmt.Sprint(from), "-i", path}
	if to > from {
		args = append(args, "-t", fmt.Sprint(to-from))
	}
	args = append(args, "-f", "rawvideo", "-pix_fmt", "rgba", "-")
	cmd := exec.Command("ffmpeg", args...)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("ffmpeg: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("ffmpeg: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	return &replayVideo{cmd: cmd, r: bufio.NewReaderSize(pipe, 1<<22), w: w, h: h, fps: fps, start: from}
}

// at は動画の中の時刻 sec のコマを返す（戻れない。終わりなら nil）。
func (v *replayVideo) at(sec float64) *image.RGBA {
	for v.cur == nil || v.start+float64(v.n)/v.fps < sec {
		img := image.NewRGBA(image.Rect(0, 0, v.w, v.h))
		if _, err := io.ReadFull(v.r, img.Pix); err != nil {
			v.failed = err
			return nil
		}
		v.cur = img
		v.n++
	}
	return v.cur
}

func replayEnvFloat(name string, def float64) float64 {
	if s := os.Getenv(name); s != "" {
		if v, err := strconv.ParseFloat(s, 64); err == nil {
			return v
		}
	}
	return def
}

func replayClock(sec float64) string {
	m := int(sec) / 60
	return fmt.Sprintf("%02d:%05.2f", m, sec-float64(m*60))
}

func TestFollowReplay(t *testing.T) {
	path := os.Getenv("IKKYOKU_REPLAY")
	if path == "" {
		t.Skip("IKKYOKU_REPLAY が無いので飛ばします（録画を追従に流すときだけ使う）")
	}
	model := os.Getenv("IKKYOKU_REPLAY_MODEL")
	if model == "" {
		t.Fatal("IKKYOKU_REPLAY_MODEL（認識器の学習データ）が要ります")
	}
	set, err := recognize.LoadDir(model)
	if err != nil {
		t.Fatalf("認識器: %v", err)
	}
	set.Use()
	logDir := os.Getenv("IKKYOKU_REPLAY_LOG")
	if logDir == "" {
		logDir = t.TempDir()
	}
	closer, err := log.Init(log.Options{Dir: logDir, Follow: true})
	if err != nil {
		t.Logf("ログ: %v", err)
	}
	defer closer.Close()

	from := replayEnvFloat("IKKYOKU_REPLAY_FROM", 0)
	to := replayEnvFloat("IKKYOKU_REPLAY_TO", 0)
	video := openReplayVideo(t, path, from, to)
	region := ikkyoku.Region{Width: video.w, Height: video.h}
	if s := os.Getenv("IKKYOKU_REPLAY_REGION"); s != "" {
		var r ikkyoku.Region
		if _, err := fmt.Sscanf(s, "%d,%d,%d,%d", &r.X, &r.Y, &r.Width, &r.Height); err != nil {
			t.Fatalf("IKKYOKU_REPLAY_REGION: %v", err)
		}
		region = r
	}

	now := from
	cam := &followcam.Camera{
		Region: func() (ikkyoku.Region, error) { return region, nil },
		Grab: func(r ikkyoku.Region) (image.Image, error) {
			img := video.at(now)
			if img == nil {
				return nil, fmt.Errorf("動画の終わりです（%v）", video.failed)
			}
			return img.SubImage(r.Rect()), nil
		},
	}
	s := NewStudyService(NewPositionService())
	s.Camera = cam
	truth := strings.Fields(os.Getenv("IKKYOKU_REPLAY_TRUTH"))
	start := strings.Fields(os.Getenv("IKKYOKU_REPLAY_MOVES"))

	// restart は平手から moves を指した局面で、追い直す（人が止めて直し、追い直したのと同じ）。
	gen := 0
	restart := func(moves []string) *followcam.Shot {
		if gen > 0 {
			cam.EndFollow()
		}
		if _, err := s.NewGame(""); err != nil {
			t.Fatalf("NewGame: %v", err)
		}
		for _, mv := range moves {
			if _, err := s.Play(mv); err != nil {
				t.Fatalf("Play %s: %v", mv, err)
			}
		}
		f := &s.follow
		f.mu.Lock()
		f.on = true
		f.gen++
		gen = f.gen
		f.lost, f.awaiting, f.awaitingCells, f.dropKey = 0, false, nil, ""
		f.mu.Unlock()
		f.smu.Lock()
		f.resetLocked()
		f.smu.Unlock()
		cam.BeginFollow()
		first, err := cam.AnchorBoard()
		if err != nil {
			t.Fatalf("AnchorBoard: %v", err)
		}
		return &first
	}
	given := restart(start)
	shown := len(s.study.MainLine())
	for {
		began := time.Now()
		log.Follow.Info("再生の時刻", "t", replayClock(now))
		soon, err := s.follow.followOnce(gen, given)
		given = nil
		if err != nil {
			t.Logf("%s 止まりました: %v", replayClock(now), err)
			break
		}
		main := s.study.MainLine()
		if len(main) != shown {
			t.Logf("%s 手順 %d 手: %s", replayClock(now), len(main), strings.Join(main[max(0, len(main)-4):], " "))
			shown = len(main)
		}
		// **正しい手順と食い違ったら、直して追い直す**（ユーザーが手で直したのと同じ）。
		if len(truth) > 0 {
			for i, mv := range main {
				if i >= len(truth) {
					break
				}
				if mv != truth[i] {
					t.Logf("%s 食い違いました: %d 手目 %s（正しくは %s）", replayClock(now), i+1, mv, truth[i])
					log.Follow.Info("再生: 食い違いました（直して追い直します）", "手数", i+1, "足した手", mv, "正しい手", truth[i],
						"動画の時刻", replayClock(now))
					given = restart(truth[:i+1])
					shown = i + 1
					break
				}
			}
		}
		wait := followTick
		if soon {
			wait = followSoon
		}
		now += (wait + time.Since(began)).Seconds()
		if video.failed != nil || (to > 0 && now >= to) {
			break
		}
	}
	t.Logf("手順（%d 手）: %s", len(s.study.MainLine()), strings.Join(s.study.MainLine(), " "))
	t.Logf("ログ: %s", logDir)
}
