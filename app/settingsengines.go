package app

// 設定タブのエンジンの登録（追加・パス・名前・色・「解析に使う」・詰み探索・並べ替え・削除）。
// 2026-12-06 に settings.go から分けた。option は settingsengineoptions.go。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/ShinteLab/ikkyoku/config"
	"github.com/ShinteLab/ikkyoku/log"
)

// EngineSettings は登録した USI エンジン 1 つ（設定タブの 1 行）。
//
// **「外部エンジンを使うか」の真偽値は持たない。** パスが空なら同梱のエンジン、
// 入っていれば外部エンジン。2 つ持つと「パスが入っているのに無効」という
// 食い違いが起きる（config.EngineEntry の注記と同じ）。
type EngineSettings struct {
	// ID は一覧の中でこのエンジンを指す識別子（操作のときに渡す）。
	ID string `json:"id"`
	// Name は画面に出す名前。**空欄なら Go 側が解決した既定の名前が入る**
	// （**前に繋いだときの名乗り** → パスのファイル名 → 「同梱エンジン」）。
	// フロントで組み立てないこと。
	Name string `json:"name"`
	// Custom は名前を人が付けたか（false なら Name は既定の解決結果）。
	//
	// 入力欄に既定の名前を書き込んでしまうと、パスを変えても名前が追従しなく
	// なるので、フロントは Custom のときだけ Name を欄に入れる。
	Custom bool `json:"custom"`
	// Path は USI エンジンの実行ファイル。空なら同梱。
	Path string `json:"path"`
	// Builtin は同梱のエンジンを使う状態か（Path が空）。**表示用。**
	// フロントで `path === ""` を判定させないため（判断の基準を Go 側に置く）。
	Builtin bool `json:"builtin"`
	// OptionCount は既定から変えた setoption の数。**表示用**（折りたたみの見出し）。
	OptionCount int `json:"optionCount"`
	// Options はこのエンジンの設定項目（宣言順 → 宣言に無いものの順）。
	//
	// **エンジンに繋ぐまでは空**（宣言は繋がないと分からない）。`OptionsKnown` が
	// その区別で、⚠️ **フロントで `options.length === 0` を「宣言が無い」と
	// 読まないこと** —— 「まだ確かめていない」と「宣言が 1 つも無い（同梱エンジン）」は
	// 別の状態で、画面に出す文言も違う。
	Options []EngineOptionSettings `json:"options"`
	// OptionsKnown は option の宣言を読み込み済みか（「接続を確認」で入る）。
	OptionsKnown bool `json:"optionsKnown"`
	// MultiPV は候補手の本数（**解析タブのエンジンの見出しで変える**）。
	//
	// ⚠️ **`Options` の一覧には出さない**（編集口を 2 つにしない。`engineOptionSettings`）。
	// **既定は解決済みで返る**（`config.DefaultMultiPV`）。
	MultiPV int `json:"multiPv"`
	// Enabled は解析に使うか。**外した登録も残る。**
	Enabled bool `json:"enabled"`
	// Mate は**詰み探索に使うか**（`go mate` で解かせる相手。2026-09-12）。
	//
	// ⚠️ **`Enabled`（解析に使う）とは独立した軸**（両方入れれば両方に使う）。
	// **片方がもう片方を外さないこと** —— チェックを入れたのに使われないのは、
	// 画面から理由が読めない。
	Mate bool `json:"mate"`
	// Disabled は登録は残すがどこでも使わないか（「無効」。⚠️ `Enabled` / `Mate` はそのまま返る。`config.EngineEntry`）。
	Disabled bool `json:"disabled"`
	// Color は評価値グラフの折れ線の色（`#rrggbb`）。
	//
	// **常に解決済みで返る**（未設定なら登録順の既定色）。⚠️ **フロントで
	// 「空なら既定」を書かないこと** —— Name / Host / Port と同じで、
	// 既定を 2 か所に持つと変えたときに食い違う。
	Color string `json:"color"`
}

// engineSettings は設定ファイルのエントリを画面に出す形にする。
//
// i は**一覧の中での位置**（未設定の色を登録順で決めるのに要る）。
func engineSettings(e config.EngineEntry, i int) EngineSettings {
	opts := engineOptionSettings(e)
	custom := 0
	for _, o := range opts {
		if o.Custom {
			custom++
		}
	}
	return EngineSettings{
		ID:           e.ID,
		Name:         e.DisplayName(),
		Custom:       e.Name != "",
		Path:         e.Path,
		Builtin:      e.Path == "",
		OptionCount:  custom,
		Options:      opts,
		OptionsKnown: len(e.OptionSpecs) > 0,
		MultiPV:      e.MultiPV(),
		Enabled:      e.Enabled,
		Mate:         e.Mate,
		Disabled:     e.Disabled,
		Color:        e.DisplayColor(i),
	}
}

// analyzeEngines は解析に走らせるエンジンを返す(AnalyzeService が使う)。
//
// playID は対局の相手（対局していなければ空）。**「解析に使う」を外していても加わる**。
//
// ⚠️ **「空なら同梱」の解決はここではなく `config.Config.EngineList`。**
// 判断を 2 か所に持たない。
func (s *SettingsService) analyzeEngines(playID string) []config.EngineEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.EnginesWith(playID)
}

// mateEngine は詰み探索に使うエンジンを 1 つ返す（**無ければ ok=false**）。
//
// ⚠️ **同梱していないので、入れていない環境が普通**（呼び出し側は「入れてください」
// と言うだけにして、通常の解析を巻き込まないこと）。
func (s *SettingsService) mateEngine() (config.EngineEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.MateEngine()
}

// engineEntry は ID で 1 つ引く（「接続を確認」がこれ 1 つを繋ぐ）。
func (s *SettingsService) engineEntry(id string) (config.EngineEntry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.entryLocked(id)
}

// entryLocked は engineEntry の中身。**ロックを取った状態で呼ぶこと。**
func (s *SettingsService) entryLocked(id string) (config.EngineEntry, bool) {
	for _, e := range s.cfg.EngineList() {
		if e.ID == id {
			return e, true
		}
	}
	return config.EngineEntry{}, false
}

// editEngines は一覧を書き換えて保存する共通処理。**ロックを取った状態で呼ぶこと。**
//
// ⚠️ **書き換える前に `EngineList()` を通す**（＝登録が空なら同梱エンジン 1 件に
// 実体化してから触る）。そうしないと、既定の同梱エンジンの「解析に使う」を外した
// つもりが**何も保存されず、次に開くとまた有効に見える**。
func (s *SettingsService) editEngines(apply func([]config.EngineEntry) []config.EngineEntry) (AppSettings, error) {
	return s.save(func(cfg *config.Config) {
		cfg.Engines = apply(cfg.EngineList())
	})
}

// checkEnginePath は指定された実行ファイルを検分して正規化する。
//
// ⚠️ **起動して繋がるかは確かめない。** 設定を保存する操作と、実際に繋がるかを見る
// 操作(AnalyzeService.CheckEngine)は別にしてある。まだ置いていないパスを先に
// 書いておく、という順序が普通にあるため(接続設定と同じ考え方)。
//
// 存在の確認だけはする。**打ち間違いは「解析を押したら繋がらない」より、
// ここで分かるほうが早い。**
func checkEnginePath(path string) (string, error) {
	p := strings.TrimSpace(strings.Trim(strings.TrimSpace(path), `"`))
	if p == "" {
		return "", nil
	}
	if info, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("その実行ファイルが見つかりません: %s", p)
	} else if info.IsDir() {
		return "", fmt.Errorf("ディレクトリではなく実行ファイルを指定してください: %s", p)
	}
	return p, nil
}

// AddEngine は一覧にエンジンを 1 つ足す（**空のパスなら同梱エンジン**）。
//
// **同じ実行ファイルを 2 つ登録できる。** option（置換表・スレッド数）を変えて
// 比べるのは正当な使い方なので、パスの重複では断らない。
func (s *SettingsService) AddEngine(path string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, err := checkEnginePath(path)
	if err != nil {
		return s.settings(), err
	}
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		// 足したものは**そのまま使える状態**にする（追加したのに解析に出てこないと、
		// なぜ出ないのかを探すことになる）。
		return append(list, config.EngineEntry{
			ID: config.NextEngineID(list), Path: p, Enabled: true,
		})
	})
}

// pickEngineFile は実行ファイルを選ぶダイアログを出す（取り消したら空文字）。
//
// **パスを手で打たせない。** 将棋エンジンは深いディレクトリに置かれることが多く、
// 打ち間違いが一番起きやすい入口。startDir はダイアログの開き始めの場所。
func (s *SettingsService) pickEngineFile(ctx context.Context, startDir string) (string, error) {
	if s.PickFile == nil {
		return "", fmt.Errorf("ダイアログを開けません")
	}
	var filters []string
	if runtime.GOOS == "windows" {
		filters = []string{"実行ファイル", "*.exe"}
	}
	picked, err := s.PickFile(ctx, "USI エンジンの実行ファイルを選ぶ", startDir, filters...)
	if err != nil {
		return "", fmt.Errorf("ファイルを選べませんでした: %w", err)
	}
	return picked, nil
}

// BrowseEngine は実行ファイルを選ぶダイアログを出し、選ばれたものを一覧に**足す**。
//
// 取り消したら何もしない。
func (s *SettingsService) BrowseEngine(ctx context.Context) (AppSettings, error) {
	// 既に登録があれば、最後に足したものの場所から開く(辿り直さずに済む)。
	start := ""
	if list := s.Config().Engines; len(list) > 0 {
		if cur := list[len(list)-1].Path; cur != "" {
			start = filepath.Dir(cur)
		}
	}
	picked, err := s.pickEngineFile(ctx, start)
	if err != nil {
		return s.Settings(), err
	}
	if picked == "" {
		return s.Settings(), nil // 取り消し。**何も変えない。**
	}
	return s.AddEngine(picked)
}

// BrowseEngineFor は既存の登録の実行ファイルを**選び直す**（一覧の行の「参照…」）。
//
// ⚠️ **BrowseEngine（追加）と混ぜないこと。** 差し替えのつもりで押したら
// 登録が増えていた、という事故になる。
func (s *SettingsService) BrowseEngineFor(ctx context.Context, id string) (AppSettings, error) {
	entry, ok := s.engineEntry(id)
	if !ok {
		return s.Settings(), fmt.Errorf("そのエンジンの登録が見つかりません")
	}
	start := ""
	if entry.Path != "" {
		start = filepath.Dir(entry.Path)
	}
	picked, err := s.pickEngineFile(ctx, start)
	if err != nil {
		return s.Settings(), err
	}
	if picked == "" {
		return s.Settings(), nil // 取り消し。**何も変えない。**
	}
	return s.SetEnginePath(id, picked)
}

// SetEnginePath は登録済みエンジンの実行ファイルを差し替える。
//
// **空にするとその登録は同梱のエンジンになる**（登録そのものは消えない）。
func (s *SettingsService) SetEnginePath(id, path string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, err := checkEnginePath(path)
	if err != nil {
		return s.settings(), err
	}
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID != id || list[i].Path == p {
				continue
			}
			list[i].Path = p
			// ⚠️ **控えてある option の宣言は捨てる**（別のエンジンの宣言なので、
			// 残すと**違うエンジンの入力欄を出す**ことになる）。
			// **値のほうは捨てない** —— 置き場所を移しただけのことがあるうえ、
			// 人が書いた値を黙って消さない（宣言に無い値として画面に残る）。
			list[i].OptionSpecs = nil
			// ⚠️ **名乗った名前も捨てる**（同じ理由。残すと**違うエンジンの
			// 名前を出す**。人が付けた `Name` のほうは捨てない）。
			list[i].EngineName = ""
		}
		return list
	})
}

// rememberEngineName はエンジンが名乗った名前（`id name`）を控える。
//
// **`Name` を付けていないときの既定の表示名になる**（`EngineEntry.DisplayName`）。
// exe のファイル名より読めるので、繋いだ時点でそちらへ寄せる。
//
// ⚠️ **公開しない**（Service の公開メソッドはフロントの API になる）。名乗りは
// **繋いで初めて分かる**ので、入口は `AnalyzeService`（「接続を確認」と解析の完了）だけ。
//
// ⚠️ **変わっていなければ書かないこと。** 解析が終わるたびに呼ばれるので、
// 素通しにすると**1 手ごとに設定ファイルを書く**（連続解析では手数ぶん）。
//
// ⚠️ **人が付けた名前（`Name`）には触らない。**
func (s *SettingsService) rememberEngineName(id, name string) {
	if id == "" || name == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if e, ok := s.entryLocked(id); !ok || e.EngineName == name {
		return
	}
	if _, err := s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].EngineName = name
			}
		}
		return list
	}); err != nil {
		log.Warn("エンジンの名乗りを控えられませんでした", "id", id, "error", err)
	}
}

// SetEngineName は表示名を付ける（空にすると既定の名前に戻る）。
//
// **同じ exe を option 違いで 2 つ登録したときに、どちらか分かるようにするため。**
// エンジンが `id name` で名乗る名前は繋がないと分からないので、それとは別に要る。
func (s *SettingsService) SetEngineName(id, name string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := strings.TrimSpace(name)
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].Name = n
			}
		}
		return list
	})
}

// SetEngineColor は評価値グラフの折れ線の色を決める（空にすると既定色に戻る）。
//
// **入口は解析タブのエンジンの見出し**（候補手を出しているところ）。設定タブでは
// なくそこに置いてあるのは、**色を変えたくなるのは折れ線と結果を見比べている
// 最中**だから。
//
// ⚠️ **色は登録に紐づく**（一覧の何番目か、ではない）。並べ替えたり 1 つ
// 外したりしても色が動かないので、**前に見ていた線と同じ色が別のエンジンを
// 指すことがない**。
func (s *SettingsService) SetEngineColor(id, color string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := strings.ToLower(strings.TrimSpace(color))
	if c != "" && !isHexColor(c) {
		return s.settings(), fmt.Errorf("色は #rrggbb で指定してください: %s", color)
	}
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].Color = c
			}
		}
		return list
	})
}

// isHexColor は `#rrggbb` かどうか。
//
// ⚠️ **選べる色の一覧（`config.EngineColors`）に限定しないこと** —— 設定ファイルは
// 手で編集する前提で、一覧の外の色を書くのは正当。画面から選べる範囲と、
// 受け付ける範囲は別物。
func isHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, r := range s[1:] {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// SetEngineEnabled は「解析に使う」を切り替える。
//
// **外しても登録は消えない。** エンジンを入れ替えて比べる作業では、外したものを
// また戻すことが多い。
func (s *SettingsService) SetEngineEnabled(id string, enabled bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].Enabled = enabled
			}
		}
		return list
	})
}

// SetEngineMate は**詰み探索に使うか**を切り替える（2026-09-12）。
//
// ⚠️ **「解析に使う」とは独立した軸。** 両方入れれば両方に使うし、詰将棋だけ
// 入れれば詰み探索にだけ使う。**片方がもう片方を外さないこと** ——
// **チェックを入れたのに使われない**のは、画面から理由が読めない
// （一度そうして直した）。詰将棋エンジンが通常の `go` にどう答えるかは
// **繋いでみないと分からない**し、**どう使うかを決めるのは人**。
//
// ⚠️ **複数入れても使うのは最初の 1 つ**（`Config.MateEngine`）。**排他にはしない** ——
// 入れ替えて比べる作業では、外したものをまた戻すことが多い（`Enabled` と同じ考え方）。
func (s *SettingsService) SetEngineMate(id string, mate bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].Mate = mate
			}
		}
		return list
	})
}

// SetEngineDisabled は**「無効」**（登録は残すが、解析・詰み探索・対局のどれにも使わない）を切り替える（2027-01-02）。
//
// ⚠️ **「解析に使う」「詰み」は触らない**（戻したときに元の使い方へ戻る）。
func (s *SettingsService) SetEngineDisabled(id string, disabled bool) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].Disabled = disabled
			}
		}
		return list
	})
}

// MoveEngine は一覧の中で登録の位置を 1 つ動かす（delta は -1 で上、+1 で下）。
//
// **並び順は表示の順序そのもの。** 解析タブのエンジンごとの結果も、評価値グラフの
// 折れ線も、勝率バーが最初に出すエンジンも、この一覧の順で決まる。**同時に走らせて
// 比べる**のが複数登録の目的なので、**よく見るものを上に置けること**は要る。
//
// ⚠️ **並び順は「優先度」ではない。** 上のエンジンが正しいという意味も、
// 先に走るという意味も無い（**解析は全部同時に走る**）。
//
// ⚠️ **「解析に使う」を外した登録も含めた一覧の中で動かす。** 走るものだけを
// 詰めて数えると、**チェックを外した瞬間に見えている順番と食い違う**。
//
// 端から先へは動かさない（**回り込ませない**）。押しても何も起きないのは、
// 一番上のものが一番下へ飛ぶより分かりやすい。
func (s *SettingsService) MoveEngine(id string, delta int) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		from := -1
		for i, e := range list {
			if e.ID == id {
				from = i
				break
			}
		}
		to := from + delta
		if from < 0 || to < 0 || to >= len(list) {
			return list
		}
		list[from], list[to] = list[to], list[from]
		return list
	})
}

// RemoveEngine は登録を消す。
//
// **全部消すと同梱エンジン 1 つに戻る**（`config.Config.EngineList`）。
// 解析できない状態に落とし込まないため。
func (s *SettingsService) RemoveEngine(id string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		out := list[:0]
		for _, e := range list {
			if e.ID != id {
				out = append(out, e)
			}
		}
		return out
	})
}
