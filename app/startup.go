package app

// 起動で作る Service の一式（`Services`）と、起動・終了の段取りのうち Wails に触れないもの（棚を開く・控えを戻す・後始末）。
// 2026-12-06 に _cmd/ikkyoku/main.go から移した。

import (
	"github.com/ShinteLab/ikkyoku/config"
	"github.com/ShinteLab/ikkyoku/log"
)

// Services は main が作る Service の一式と、起動時に読んだ設定（2026-11-13 に main() を関数へ割ったときにまとめた）。
// ⚠️ **Cfg は起動時の写し**（設定タブで変えた値は SettingsService が持つ）。
//
// ⚠️ **これ自体は Wails の Service ではない**（登録しない）。だからメソッドを公開してよい ——
// 逆に、**ここに並ぶ Service に main 用の公開メソッドを足さないこと**（フロントの API になる）。
// `CaptureService` はウィンドウを触るので `_cmd/ikkyoku` に残っている（ここには入らない）。
type Services struct {
	Cfg      config.Config
	Settings *SettingsService
	Position *PositionService
	Training *TrainingService
	Font     *FontService
	Study    *StudyService
	Analyze  *AnalyzeService
	Kifu     *KifuService
	Diag     *DiagService
	// Issues は ⚠ の一覧（`NewStartupIssues`）。
	Issues *IssueService
	// StudyStore は検討の控え（`OpenStudyStore` が開く。開けなければ nil）。
	StudyStore *StudyStore
}

// NewServices は Service を作る（設定を読み、読めなければ ⚠ に載せる）。
// version は設定に書き残すアプリの版（`SettingsService.AppVersion`）。
func NewServices(version string, issues *IssueService) *Services {
	settingsSvc := NewSettingsService()
	settingsSvc.AppVersion = version
	cfg := settingsSvc.Config()
	if backup, err := settingsSvc.LoadProblem(); err != nil {
		effect := "既定の設定で動いています。設定を変えると、読めなかったファイルは上書きされます"
		detail := err.Error()
		if backup != "" {
			effect = "既定の設定で動いています（読めなかったファイルは写しを残しました）"
			detail += "\n写し: " + backup
		}
		issues.Set(Issue{
			Key: issueConfig, Level: IssueError,
			Title: "設定ファイルを読めません", Effect: effect, Detail: detail,
		})
	}
	positionSvc := NewPositionService()
	trainingSvc := NewTrainingService(settingsSvc)
	// 「駒の字」（設定タブ）。端末に入っているフォントから駒の字を焼く。
	// **盤に当てるのはフロント**で、ここが返すのは family 名と data URL まで。
	fontSvc := NewFontService(settingsSvc)
	// 局面を持つ Service は 2 つあり、**別のものを持っている**（混同しないこと）。
	//
	//   positionSvc … 訂正タブ。認識の誤りを直す面。未決・不正でよい
	//   studySvc    … 解析タブ。確定した局面。**訂正タブから写しを採る**
	//
	// 受け渡しは studySvc.Adopt の 1 か所だけ（訂正タブの「この局面を解析する」）。
	studySvc := NewStudyService(positionSvc)
	// 解析は**確定した局面**にだけかかる。局面を持っているのは studySvc なので、
	// フロントから SFEN を渡してもらうのではなく、あちらから読む。
	analyzeSvc := NewAnalyzeService(studySvc, settingsSvc)
	// 棋譜データベース（棚）。**実装は kicho のままで、ikkyoku は利用する側**。
	// ⚠️ **開けなくてもアプリは動く**（設計原則3）——「解析する」の行き先を持つので
	// studySvc のあとに作り、開くのは下（失敗しても起動を止めない）。
	kifuSvc := NewKifuService(studySvc)
	// フロントが生きているかの計測だけを持つ Service(diagservice.go)。
	// 局面にもキャプチャにも関与しない。
	diagSvc := NewDiagService()
	return &Services{
		Cfg: cfg, Settings: settingsSvc, Position: positionSvc,
		Training: trainingSvc, Font: fontSvc, Study: studySvc, Analyze: analyzeSvc,
		Kifu: kifuSvc, Diag: diagSvc, Issues: issues,
	}
}

// OpenKifuDB は棚を開き、設定タブで場所を変えたときに開き直す口を繋ぐ。
func (s *Services) OpenKifuDB() {
	cfg, settingsSvc, kifuSvc, issues := s.Cfg, s.Settings, s.Kifu, s.Issues
	// 棚を開く。⚠️ **失敗してもここで止めない** —— 理由は KifuService が抱えて
	// 設定タブに出す（撮った 1 局面と貼った棋譜の解析は棚に依らない。設計原則3）。
	// ⚠️ **開けたかどうかを ⚠ に合わせること**（開き直すたびに。直ったら消える）。
	openKifuDB := func(path string) {
		kifuSvc.Open(path)
		SyncKifuDBIssue(issues, kifuSvc.Status())
	}
	if dbPath, err := cfg.KifuDB(); err != nil {
		log.Warn("棋譜データベースの場所を決められませんでした", "error", err)
		SyncKifuDBIssue(issues, KifuDBStatus{Error: err.Error()})
	} else {
		openKifuDB(dbPath)
	}
	// 設定タブで場所を変えたらその場で開き直す（認識器の読み込み元と同じ扱い）。
	settingsSvc.OnKifuDBPath = openKifuDB
}

// OpenStudyStore は検討の控えを開いて前回の続きを戻す（開けなければ StudyStore は nil。⚠ に載せる）。
func (s *Services) OpenStudyStore() {
	cfg, studySvc, kifuSvc, issues := s.Cfg, s.Study, s.Kifu, s.Issues
	// 検討の控え（2026-09-16）。**再起動しても前回の続きから始められるように、
	// 木と評価値を丸ごと残す。**
	//
	// ⚠️ **棚（`kicho`）とは別の話。** 棚の主キーは `(source, source_id)` なので
	// **中継を撮っている最中は行が作れない**（まだ「棋譜」ではない）。
	// ⚠️ **開けなくても起動を止めないこと**（設計原則3）—— 控えはおまけ。
	// ⚠️ **`Restore` を `Start` より先に呼ぶこと** —— 逆にすると、復元する前の
	// 空の状態を控えに書いてしまう。
	var studyStore *StudyStore
	if dir, err := cfg.StudyDir(); err != nil {
		log.Warn("検討の控えの場所を決められませんでした", "error", err)
		issues.Set(Issue{
			Key: issueStudyStore, Level: IssueWarn,
			Title:  "検討の控えの場所を決められません",
			Effect: "解析した内容が残らず、次の起動で前回の続きから始められません",
			Detail: err.Error(),
		})
	} else {
		studyStore = NewStudyStore(dir, studySvc)
		// ⚠️ **設定「起動したら前回の検討を開く」を外していれば戻さない**（2026-12-06。`SkipStudyResume`）。
		// 止めるのは起動時に開くことだけで、控えを書くこと（`Start`）と、棋譜タブや同じ棋譜の
		// 読み込み直しで続きを開く口は今までどおり。
		if cfg.SkipStudyResume {
			log.Debug("設定により前回の検討を開きません", "dir", dir)
		} else if ok, err := studyStore.Restore(); err != nil {
			log.Warn("前回の検討を戻せませんでした", "dir", dir, "error", err)
			issues.Set(Issue{
				Key: issueStudyStore, Level: IssueWarn,
				Title:  "前回の検討を戻せませんでした",
				Effect: "前回の続きからは始められません",
				Detail: dir + "\n" + err.Error(),
			})
		} else if !ok {
			log.Debug("戻す検討はありませんでした", "dir", dir)
		}
		studyStore.Start()
		// ⚠️ **棋譜タブにも繋ぐこと**（2026-09-16。Step 2）。棚から「解析する」を
		// 押したときに**前の検討の続きを開く**のと、一覧の「解析あり」の印。
		// ⚠️ **繋がなくても棚も解析も動く**（印が出ず、毎回まっさらに始まるだけ）。
		kifuSvc.Store = studyStore
	}
	s.StudyStore = studyStore
}

// Close は終了の後始末のうち Service の分（`_cmd/ikkyoku` の quit がウィンドウの状態を保存したあとに呼ぶ）。
func (s *Services) Close() {
	s.Analyze.Close()
	// ⚠️ **解析を止めてから控えること。** 先に控えると、**止める直前まで
	// 届いていた評価値が落ちる**（間引きの幅だけ遅れて届くため）。
	if s.StudyStore != nil {
		_ = s.StudyStore.Close()
	}
	s.Kifu.Close()
}

// EnginePaths は登録してある外部エンジンの実行ファイルのパス（`CaptureService.engineNames` に差し込む。設定から読む）。
func (s *Services) EnginePaths() []string {
	var out []string
	for _, e := range s.Settings.Config().Engines {
		out = append(out, e.Path) // 空は同梱（同じプロセスなので下げられない）
	}
	return out
}

// DockPane は切り離した窓（kind は "graph" / "side" / "moves"）をドックへ戻す（`CaptureService.onPaneShowFailed` に差し込む）。
func (s *Services) DockPane(kind string) {
	settingsSvc := s.Settings
	var err error
	switch kind {
	case "graph":
		_, err = settingsSvc.SetEvalGraphDetached(false)
	case "side":
		_, err = settingsSvc.SetStudyPaneDetached(false)
	case "moves":
		_, err = settingsSvc.SetMovePaneDetached(false)
	}
	if err != nil {
		log.Error("ドックに戻せませんでした", "window", kind, "error", err)
	}
}
