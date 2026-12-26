# インストールと初回起動

ikkyoku は GitHub の [Releases](https://github.com/ShinteLab/ikkyoku/releases) から、Windows 用の zip（`ikkyoku-<版>_windows_amd64.zip`）で配布しています。
インストーラはありません。好きなフォルダに展開し、`ikkyoku.exe` をそのまま起動します。

## Windows

画面の表示に WebView2 ランタイムを使います。Windows 11 には最初から入っています。
Windows 10 で起動しないときは、[Microsoft の WebView2 のページ](https://developer.microsoft.com/microsoft-edge/webview2/)から「Evergreen Bootstrapper」を入れてください。

### 初回起動の警告（SmartScreen）

ikkyoku には発行元の署名がありません。そのため、初めて起動するときに Windows に止められることがあります。ファイルは壊れていません。

zip を**展開する前に**、zip のプロパティの「全般」の下にある「許可する」にチェックを入れて「OK」を押しておくと、警告は出ません。
PowerShell なら `Unblock-File .\ikkyoku-*.zip` でも同じです。

そのまま起動して「Windows によって PC が保護されました」と出たときは、「詳細情報」→「実行」を押してください。

Windows 11 の「スマート アプリ コントロール」がオンのときは、署名の無いアプリはブロックされ、上の手順では起動できません。

## 盤面の読み取りについて

最初から入っている読み取りは、コンピュータで描いた盤だけから作った入門用です。中継やゲームの画面は使っていないので、
そのままでは読み違えることがあります。見る画面の局面を数枚教えると減らせます。手順は
[「盤面の読み取りを自分で育てる」](_docs/grow-model.md)を見てください。

## 更新と削除

- **更新**: 新しい zip の `ikkyoku.exe` で置き換えます。設定と棋譜はそのまま残ります
- **削除**: 展開したフォルダを消します。設定と棋譜は `%APPDATA%\ikkyoku` にあるので、要らなければそれも消します
