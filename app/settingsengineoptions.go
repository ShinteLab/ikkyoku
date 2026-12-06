package app

// エンジンの option（`setoption` の値・MultiPV・既定に戻す）。
// 2026-12-06 に settings.go から分けた。

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ShinteLab/ikkyoku/config"
	"github.com/ShinteLab/ikkyoku/log"
)

// EngineOptionSettings は USI の option 1 つを画面に出す形にしたもの。
//
// **入力欄の形は Type で決まる**（check → チェックボックス、spin → 数値、
// combo → 選択、string/filename → テキスト、button → 押すだけ）。
// ⚠️ **フロントで型ごとの既定値や範囲を組み立てないこと** —— 宣言はエンジンごとに
// 違うので、写しを持つと必ず食い違う。
type EngineOptionSettings struct {
	Name string `json:"name"`
	// Type は "check" / "spin" / "combo" / "button" / "string" / "filename"。
	//
	// ⚠️ **宣言が無い（設定ファイルに手で書いた）ものは "string" で返す。**
	// 型が分からないだけで、値としては正当（宣言していない option を受け付ける
	// エンジンがある）。⚠️ **黙って捨てないこと。**
	Type string `json:"type"`
	// Value は今の値（設定に無ければ宣言された既定値）。
	Value string `json:"value"`
	// Default は宣言された既定値（**「既定に戻す」で戻る先**）。
	Default string `json:"default"`
	// Custom は人が既定から変えたか（＝設定ファイルに書いてあるか）。
	Custom bool `json:"custom"`
	// Known はエンジンが宣言している option か。
	//
	// false は「設定ファイルに書いてあるが、エンジンは宣言していない」。
	// **送りはする**（`core/usi/client.plannedOptions` が拾う）ので、
	// 画面でもそう出す（消す口だけ用意する）。
	Known bool `json:"known"`
	// Min / Max は spin の範囲（Has* が false なら宣言が無かった）。
	Min    int  `json:"min"`
	Max    int  `json:"max"`
	HasMin bool `json:"hasMin"`
	HasMax bool `json:"hasMax"`
	// Vars は combo の選択肢。
	Vars []string `json:"vars"`
}

// engineOptionSettings は 1 つの登録の option を画面に出す順に並べる。
//
// 並びは**エンジンが宣言した順**、そのあとに**宣言に無い値**（設定ファイルに
// 手で書いたもの・実行ファイルを差し替えて宣言だけ捨てたもの）を名前順で。
// ⚠️ **宣言の順を並べ替えないこと**（`EngineInfo.Declared` の注記）。
// ⚠️ **MultiPV はこの一覧に出さない**（2026-08-15）。**入口は解析タブの
// エンジンの見出し**（候補手を見ながら増やすものなので）。ここにも欄を置くと
// **同じ値の編集口が 2 つ**になり、どちらが今の値か分からなくなる。
// ⚠️ **値そのものは `Options` に入っている**（`EngineEntry.MultiPV`）。
// 「出さない」だけで「持たない」ではない。
func engineOptionSettings(e config.EngineEntry) []EngineOptionSettings {
	out := make([]EngineOptionSettings, 0, len(e.OptionSpecs)+len(e.Options))
	seen := map[string]bool{config.MultiPVOption: true}
	for _, o := range e.OptionSpecs {
		if o.Name == config.MultiPVOption {
			continue
		}
		seen[o.Name] = true
		value, custom := e.OptionValue(o)
		out = append(out, EngineOptionSettings{
			Name: o.Name, Type: o.Type, Value: value, Default: o.Default,
			Custom: custom, Known: true,
			Min: o.Min, Max: o.Max, HasMin: o.HasMin, HasMax: o.HasMax, Vars: o.Vars,
		})
	}
	rest := make([]string, 0, len(e.Options))
	for name := range e.Options {
		if !seen[name] {
			rest = append(rest, name)
		}
	}
	sort.Strings(rest)
	for _, name := range rest {
		out = append(out, EngineOptionSettings{
			Name: name, Type: "string", Value: e.Options[name], Custom: true,
		})
	}
	return out
}

// setEngineOptionSpecs はエンジンが宣言した option を控える（「接続を確認」の後）。
//
// ⚠️ **公開しない**（Service の公開メソッドはフロントの API になる）。宣言は
// **繋いで初めて分かる**ので、入口は `AnalyzeService.CheckEngine` の 1 つだけ。
//
// ⚠️ **控えるのは宣言だけで、値（`Options`）には触らない。** 人が書いた値を
// 繋ぎ直しただけで消さない（宣言に無い値は画面でもそう出る）。
func (s *SettingsService) setEngineOptionSpecs(id string, specs []config.EngineOption) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID == id {
				list[i].OptionSpecs = specs
			}
		}
		return list
	}); err != nil {
		log.Warn("エンジンの option を控えられませんでした", "id", id, "error", err)
	}
}

// SetEngineOption は `setoption` で送る値を 1 つ決める（設定タブのエンジンの行）。
//
// **空文字にすると設定から消え、エンジンが宣言した既定値に戻る**（＝送られるのは
// 既定値。`core/usi/client.plannedOptions`）。⚠️ **既定と同じ値を書き込んだときも
// 消す** —— 書き残すと「エンジンの既定に従う」という指定ができなくなり、
// **エンジンのバージョンが上がって既定が変わっても古い値で固まる**（しかも
// 画面では気づけない）。
//
// ⚠️ **値の検分は宣言があるときだけ。** 宣言に無い名前も受ける（宣言していない
// option を受け付けるエンジンがあり、**設定ファイルを手で編集する経路を塞がない**）。
//
// ⚠️ **`isready` の前にしか効かない option なので、繋ぎ直しが要る。** 判断は
// `AnalyzeService.engineKey`（パス + options の指紋）が持っているので、
// **ここで接続を触らないこと。**
func (s *SettingsService) SetEngineOption(id, name, value string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	n := strings.TrimSpace(name)
	if n == "" {
		return s.settings(), fmt.Errorf("option 名が空です")
	}
	entry, ok := s.entryLocked(id)
	if !ok {
		return s.settings(), fmt.Errorf("そのエンジンの登録が見つかりません")
	}
	v := strings.TrimSpace(value)
	spec, known := entry.OptionSpec(n)
	if known {
		var err error
		if v, err = checkOptionValue(spec, v); err != nil {
			return s.settings(), err
		}
	}
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			// **既定に戻すときは行ごと消す**（上の注記）。
			if v == "" || (known && v == spec.Default) {
				delete(list[i].Options, n)
				if len(list[i].Options) == 0 {
					list[i].Options = nil
				}
				continue
			}
			if list[i].Options == nil {
				list[i].Options = map[string]string{}
			}
			list[i].Options[n] = v
		}
		return list
	})
}

// checkOptionValue は宣言に照らして値を検分する（通れば送る形に正規化して返す）。
//
// **弾くのは「エンジンが必ず断る値」だけ。** 範囲外の spin や、選択肢に無い combo は
// 送っても無視されるうえ、**`setoption` には応答が返らないので画面では気づけない**。
// 入れた瞬間に断るほうが早い。
func checkOptionValue(o config.EngineOption, v string) (string, error) {
	switch o.Type {
	case "button":
		// ⚠️ **button は値を持たない**（送ること自体が「押した」という動作）。
		// 設定として保存する対象ではない。
		return "", fmt.Errorf("%s は押すだけの項目で、値を設定できません", o.Name)
	case "check":
		if v == "" {
			return "", nil
		}
		switch strings.ToLower(v) {
		case "true":
			return "true", nil
		case "false":
			return "false", nil
		}
		return "", fmt.Errorf("%s は true / false で指定してください: %s", o.Name, v)
	case "spin":
		if v == "" {
			return "", nil
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			return "", fmt.Errorf("%s は整数で指定してください: %s", o.Name, v)
		}
		if o.HasMin && n < o.Min {
			return "", fmt.Errorf("%s は %d 以上で指定してください: %d", o.Name, o.Min, n)
		}
		if o.HasMax && n > o.Max {
			return "", fmt.Errorf("%s は %d 以下で指定してください: %d", o.Name, o.Max, n)
		}
		return strconv.Itoa(n), nil
	case "combo":
		if v == "" || len(o.Vars) == 0 {
			return v, nil
		}
		if slices.Contains(o.Vars, v) {
			return v, nil
		}
		return "", fmt.Errorf("%s に選べない値です: %s", o.Name, v)
	}
	// string / filename と、型の分からないもの。**そのまま通す。**
	return v, nil
}

// SetEngineMultiPV は候補手の本数を決める（解析タブのエンジンの見出し）。
//
// **入口をそこに置いてあるのが要点**（2026-08-15。以前は解析の行に**全エンジン
// 共通**の欄が 1 つあった）。本数を変えたくなるのは**候補手を読んでいる最中**で、
// しかも**どれくらい出すかはエンジンごとに変えたい**（速いエンジンは多めに、
// 重いエンジンは 1 本、など）。
//
// ⚠️ **保存先は `Options["MultiPV"]`**（エンジンが宣言している option そのもの）。
// 専用の欄を作らないのは、**同じ値の置き場所を 2 つ持たない**ため。
//
// ⚠️ **繋ぎ直しは要らない。** これは探索ごとに送る option なので、
// `AnalyzeService.engineKey`（接続の指紋）からは外してある。
func (s *SettingsService) SetEngineMultiPV(id string, n int) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n < 1 {
		return s.settings(), fmt.Errorf("候補手の本数は 1 以上で指定してください: %d", n)
	}
	entry, ok := s.entryLocked(id)
	if !ok {
		return s.settings(), fmt.Errorf("そのエンジンの登録が見つかりません")
	}
	// エンジンが上限を宣言しているなら、それを超える値は断る（送っても無視されるうえ、
	// **`setoption` には応答が返らないので画面では気づけない**）。
	if spec, known := entry.OptionSpec(config.MultiPVOption); known && spec.HasMax && n > spec.Max {
		return s.settings(), fmt.Errorf("このエンジンの候補手は %d 本までです: %d", spec.Max, n)
	}
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			if list[i].Options == nil {
				list[i].Options = map[string]string{}
			}
			// ⚠️ **既定（`DefaultMultiPV`）と同じでも書き残す。** ほかの option と
			// 違って、ここでの既定は**エンジンの宣言ではなくアプリの都合**なので、
			// 消すと「エンジンの既定に従う」ではなく「アプリの既定に戻る」になる。
			// **選んだ値がそのまま残るほうが素直。**
			list[i].Options[config.MultiPVOption] = strconv.Itoa(n)
		}
		return list
	})
}

// ResetEngineOptions は設定した値を全部捨てて、エンジンの既定に戻す。
//
// **宣言（`OptionSpecs`）は捨てない** —— 入力欄が作れなくなるので、
// 戻す先が画面から消えてしまう。
//
// ⚠️ **候補手の本数（`MultiPV`）も残す。** このボタンが並んでいるのは
// 設定タブの option の一覧で、**そこに MultiPV は出ていない**（入口は解析タブ）。
// 出ていないものを巻き添えで戻すと、**押した本人に何が起きたか分からない。**
func (s *SettingsService) ResetEngineOptions(id string) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.editEngines(func(list []config.EngineEntry) []config.EngineEntry {
		for i := range list {
			if list[i].ID != id {
				continue
			}
			keep := list[i].Options[config.MultiPVOption]
			list[i].Options = nil
			if keep != "" {
				list[i].Options = map[string]string{config.MultiPVOption: keep}
			}
		}
		return list
	})
}
