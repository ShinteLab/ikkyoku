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
//	                                    正しい手に直して追い直す（ログに「食い違いました」）。打った駒を聞かれたら
//	                                    （`DropChoices`）、人が帯で選んだのと同じく正しい候補を選ぶ（ログに「打った駒を選びました」）
//	IKKYOKU_REPLAY_NOANSWER=1           打った駒を聞かれても選ばない（聞かれていることに人が気づかなかったのと同じ。2026-12-10）
//	IKKYOKU_REPLAY_LOG=<ディレクトリ>   追従のログ（ikkyoku-follow_<日付>.log）の置き場所（既定は一時ディレクトリ）
//	IKKYOKU_REPLAY_DEBUG=1              録画（設定「中継の録画とログを残す（デバッグ）」と同じ）を LOG の下の follow/ に残す
//
// 終わりに標準エラーへ **`REPLAY_METRICS {json}` の 1 行**を出す（2026-12-09）。中身は本譜の手順（`moves`）・
// 手ごとに今の手が入った動画の時刻（`at`。秒）・見失いの列（`lostRuns`。繋がらない周が続いた数と、手が足されて戻ったか）・
// 直した回数・周の数。定数を録画で測るときにこれを集める（スキル `ikkyoku-follow` の「定数を録画で測る」）。
//
// ⚠️ **時刻は動画の中の時刻で進める**（1 周ごとに「次の 1 周までの間」と、その周にかかった時間だけ進む）。
// 実機より速く回せるが、1 周の段取りは `followOnce` そのもの。

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ShinteLab/ikkyoku"
	"github.com/ShinteLab/ikkyoku/followcam"
	"github.com/ShinteLab/ikkyoku/log"
	"github.com/ShinteLab/ikkyoku/position"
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
	if os.Getenv("IKKYOKU_REPLAY_DEBUG") == "1" {
		cam.SetDebug(true)
	}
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
	shownResets, shownTail := 0, 0
	m := newReplayMetrics(s.study.MainLine())
	for {
		m.Cycles++
		began := time.Now()
		log.Follow.Info("再生の時刻", "t", replayClock(now))
		soon, err := s.follow.followOnce(gen, given)
		given = nil
		if err != nil {
			t.Logf("%s 止まりました: %v", replayClock(now), err)
			break
		}
		// **打った駒を聞かれたら、正しい手順の候補を選ぶ**（2026-12-10。人が枠の下の帯で選んだのと同じ）。
		if len(truth) > 0 && os.Getenv("IKKYOKU_REPLAY_NOANSWER") != "1" {
			s.follow.smu.Lock()
			off := s.follow.dropOffer
			s.follow.smu.Unlock()
			if off != nil {
				line := s.study.MainLine()
				for _, c := range off.cands {
					if n := len(line) + len(c); n <= len(truth) && slices.Equal(truth[len(line):n], c) {
						if _, err := s.FollowChoose(c); err == nil {
							t.Logf("%s 打った駒を選びました: %s", replayClock(now), strings.Join(c, " "))
							log.Follow.Info("再生: 打った駒を選びました（人が帯で選んだのと同じ）", "手", c, "動画の時刻", replayClock(now))
						}
						break
					}
				}
			}
		}
		main := s.study.MainLine()
		s.follow.mu.Lock()
		lost, status := s.follow.lost, s.follow.status
		s.follow.mu.Unlock()
		m.cycle(now, main, lost, status)
		if len(main) != shown {
			t.Logf("%s 手順 %d 手: %s", replayClock(now), len(main), strings.Join(main[max(0, len(main)-4):], " "))
			shown = len(main)
		}
		// **仕切り直しの先**（2026-12-09）。根からの手順（MainLine）は仕切り直しで止まるので、最後の断片を別に出す。
		if resets := replayResets(s.study); resets != shownResets || (resets > 0 && len(s.study.TailLine()) != shownTail) {
			tail := s.study.TailLine()
			if resets != shownResets {
				r, _ := s.study.TailRoot().SFEN()
				t.Logf("%s 仕切り直し %d 回目: %s", replayClock(now), resets, r)
			} else {
				t.Logf("%s 仕切り直しの先 %d 手: %s", replayClock(now), len(tail), strings.Join(tail[max(0, len(tail)-4):], " "))
			}
			shownResets, shownTail = resets, len(tail)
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
					m.Corrections++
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
	cam.EndFollow()
	m.finish(now)
	if b, err := json.Marshal(m); err == nil {
		fmt.Fprintf(os.Stderr, "REPLAY_METRICS %s\n", b)
	}
	t.Logf("手順（%d 手）: %s", len(s.study.MainLine()), strings.Join(s.study.MainLine(), " "))
	if n := replayResets(s.study); n > 0 {
		r, _ := s.study.TailRoot().SFEN()
		_, tip, _ := s.study.MainTip()
		end := ""
		if tip != nil {
			end, _ = tip.SFEN()
		}
		t.Logf("仕切り直し %d 回・最後の断片（%s から %d 手）: %s", n, r, len(s.study.TailLine()), strings.Join(s.study.TailLine(), " "))
		t.Logf("先端の局面: %s", end)
	}
	t.Logf("ログ: %s", logDir)
}

// replayMetrics は 1 回流した結果の数字（`REPLAY_METRICS` の 1 行）。
type replayMetrics struct {
	Moves       []string        `json:"moves"`
	At          []float64       `json:"at"` // 手ごとに、今の手が入った動画の時刻（秒）。差し替えた手はその時刻
	LostRuns    []replayLostRun `json:"lostRuns"`
	Corrections int             `json:"corrections"`
	Cycles      int             `json:"cycles"`
	End         float64         `json:"end"`

	lost  int // 今続いている繋がらない周の数
	run   replayLostRun
	shown int
}

// replayLostRun は**繋がらない周が続いた 1 列**（`follower.lost` が 0 に戻るまで）。
type replayLostRun struct {
	From   float64 `json:"from"`
	To     float64 `json:"to"`
	Cycles int     `json:"cycles"`
	// Recovered は列が終わった周に手が足された（追いついて戻った）。偽なら「変わっていない」などで数え直しただけか、終わりまで続いた。
	Recovered bool `json:"recovered"`
	// Status は「見失っています」を出していたらその文（`followLostLimit` に届いた列だけ）。
	Status string `json:"status,omitempty"`
}

func newReplayMetrics(main []string) *replayMetrics {
	m := &replayMetrics{}
	m.track(0, main)
	m.shown = len(main)
	return m
}

// track は本譜の手順を写し、変わったところから先の手に今の時刻を付ける。
func (m *replayMetrics) track(now float64, main []string) {
	i := 0
	for i < len(main) && i < len(m.Moves) && main[i] == m.Moves[i] {
		i++
	}
	m.At = m.At[:i]
	for ; i < len(main); i++ {
		m.At = append(m.At, now)
	}
	m.Moves = append([]string(nil), main...)
}

// cycle は 1 周の終わりの様子を数える。
func (m *replayMetrics) cycle(now float64, main []string, lost int, status string) {
	grew := len(main) > m.shown
	m.track(now, main)
	m.shown = len(main)
	if lost > 0 && m.lost == 0 {
		m.run = replayLostRun{From: now}
	}
	if lost >= followLostLimit {
		m.run.Status = status
	}
	if lost == 0 && m.lost > 0 {
		m.run.To, m.run.Cycles, m.run.Recovered = now, m.lost, grew
		m.LostRuns = append(m.LostRuns, m.run)
	}
	m.lost = lost
}

func (m *replayMetrics) finish(now float64) {
	m.End = now
	if m.lost > 0 {
		m.run.To, m.run.Cycles = now, m.lost
		m.LostRuns = append(m.LostRuns, m.run)
	}
}

// replayResets は本譜の上の仕切り直しの数（2026-12-09）。
func replayResets(st *position.Study) int {
	n := 0
	for _, x := range st.Nodes() {
		if x.Reset && x.Main {
			n++
		}
	}
	return n
}
