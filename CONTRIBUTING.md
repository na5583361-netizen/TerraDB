# TerraDB 開発ガイド

新しいチャットで作業を引き継ぐときは、`git status --short --branch` と `git log -1 --oneline` で現在地を確かめます。[開発規約](AGENTS.md)と [Phase 12 の引き継ぎ](docs/phase-12-handoff.md)を読み、手元のブランチに対象の実装が含まれているか確認してください。

## 開発を始める

Linux または Windows に [Go](https://go.dev/dl/) 1.26.0 以上をインストールします。現在は標準ライブラリだけで動くため、外部 DB や認証情報は不要です。リポジトリのルートで実行してください。

```sh
go version
go run ./cmd/terradb -db :memory:
```

`TerraDB v0.12.0` と表示されたら、`SET message Hello TerraDB`、`GET message`、`RANGE message message`、`EXIT` を順に入力します。`OK`、`Hello TerraDB`、`message Hello TerraDB` が返り、終了することを確認します。`-db :memory:` では終了時にデータが消え、`COMPACT` は使えません。

SQL 解析は `LEX SELECT * FROM t;` と `PARSE SELECT * FROM t;` で試せます。表の登録は不要です。[SQL 文法](docs/sql-grammar.md)と [Phase 6 の学習資料](docs/learning/phase-06.md)でエラーの読み方と AST を確認してください。字句解析は `go test -fuzz=FuzzLexer -fuzztime=30s ./internal/sql`、構文解析は `go test -fuzz=FuzzParse -fuzztime=30s ./internal/sql` で追加の入力を生成できます。

SQL 実行は[Phase 7 の学習資料](docs/learning/phase-07.md)の `users` で確認します。`go test -run TestSQLSessions -v ./cmd/terradb` で入力から再起動後の検索まで、`go test -run TestExplainAndIndexAccess -v ./internal/executor` で主キー検索の候補数まで検証できます。

Web 管理画面は `go run ./cmd/terradb -web -web-addr 127.0.0.1:0 -db :memory:` で起動し、ブラウザーで端末に表示された URL を開きます。[2 タブの実習](docs/learning/phase-11.md)で未確定行の見え方を確認します。[静的ファイル](internal/web/static/)は Go に埋め込むため、変更後は再起動します。外部へのポート転送は避けてください。

- `go test -count=1 ./internal/web` で [JSON API](docs/web-api.md)、入力検証、期限切れ、確定後の応答消失を検証します。`go test -count=1 -run TestWeb -v ./cmd/terradb` で起動と TCP との併用、WAL 復旧を確認します。
- 任意のブラウザー試験は Python 3、Playwright、Chromium がある環境で `python3 scripts/web_e2e.py` を実行します。[再現手順](docs/phase-11-handoff.md#ブラウザーで再現する)を参照してください。
- 画面変更時は[操作手順](docs/web-guide.md)に沿い、空の結果と取得エラーの区別、更新の確認と取り消し、明暗の切り替え、狭い画面、キーボード操作を実ブラウザーで確認します。画面写真にはテスト用のデータを使い、セッショントークンを含めないでください。

TCP の確認は[操作手順](docs/tcp-guide.md)に沿って行います。`go test -count=1 ./internal/wire` でフレーム境界とクライアントの異常系、`go test -count=1 -run TestTCP -v ./cmd/terradb` で複数接続や子プロセスの動作を確認します。テストは一時 DB とループバックの動的ポートを使います。

WAL の検証には `go test -count=1 -v ./internal/storage -run WAL` を使います。子プロセスの強制終了はテストの一時 DB に限定します。[復旧手順](docs/recovery.md)も確認してください。

トランザクションは[Phase 8 の学習資料](docs/learning/phase-08.md)で確定・破棄・制約違反を試せます。複数の利用者を模擬するには `go test -race -count=10 -run TestConcurrentSessions ./internal/executor` を実行します。1 つの `storage.DB` を共有し、利用者ごとに `executor.NewSession(db)` を作って終了時に `Close` を呼び出します。

ファイルを使う検証では、ハードリンクが使えるローカルディレクトリに未使用のパスを用意します。[Phase 3 の実験](docs/learning/phase-03.md)に従い、`COMPACT` の前後で `STATS` と全キーの値を確認し、同じパスを再度開いて削除済みキーが復活しないことを確かめます。Go テストでは `t.TempDir()` を使います。

## 性能と公開候補を確認する

[Phase 12 の実習](docs/learning/phase-12.md)に沿い、`go test -run '^$' -bench '^BenchmarkKeyList$' -benchmem -count=5 ./internal/web` でページ取得を測ります。比較には[同じ条件とベンチマークを使う手順](docs/performance.md)を使ってください。結果の値・順序・件数を先に確認し、Race Detector やプロファイルを有効にした時間は分けます。共有 CI に絶対時間のしきい値は設けません。

`go test -count=1 -run TestStandaloneRestore ./cmd/terradb` は一時ディレクトリへ単体バイナリをビルドし、埋め込み Web ファイル、WAL を含む複製からの復旧、更新と再起動を確認します。[公開前チェックリスト](docs/release-checklist.md)に OS ごとの操作とバックアップの手順があります。

## 変更を準備する

1. [ロードマップ](docs/roadmap.md)で対象 Phase の到達目標を確認し、[設計書](docs/architecture.md)と既存のテストを読みます。
2. 期待する振る舞いをテストで表します。正常な入力に加えて、失敗を呼び出し元が検出できることも確認します。
3. 変更を目的に必要な範囲に絞り、既存の挙動を維持します。設計を変えた場合は理由と影響を設計書に残します。
4. 両言語の README、変更履歴、ロードマップ、該当 Phase の日本語学習資料に変更を反映します。今後の予定と実装済みの機能を区別してください。

## 手元で確認する

```sh
gofmt -l .
go vet ./...
go test ./...
go test -count=1 ./...
go test -count=1 -json ./...
go test -race -count=1 ./...
go test -cover ./...
go build ./...
git diff --check
go run ./cmd/terradb -db :memory:
```

`gofmt -l .` にファイル名が表示されたら、自分が変更したファイルを `gofmt -w cmd/terradb/main.go` のように指定して整形し、再確認します。テストをキャッシュなしで詳しく見るには `go test -count=1 -v ./...` を実行します。

[GitHub Actions](.github/workflows/ci.yml) は push とプルリクエストを契機に Go 1.26 系で Linux と Windows の検証を行います。再起動の検証では CLI を複数回起動し、整理前後・再起動後の範囲検索とファイルの縮小、テーブル定義の復元・行の検証をそれぞれ確かめます。SQL の解析とエラー後の継続、行の再検索、表を削除した後に同名のキーが残ること、確定・取り消し・未確定終了を経た行も確認します。Linux では Race Detector を実行します。手元での `-race` には対応環境と C コンパイラが必要です。[Phase 5 の学習資料](docs/learning/phase-05.md)でスキーマと型検証を試せます。[Phase 4 の学習資料](docs/learning/phase-04.md)に索引の検証方法とベンチマークの再現手順があります。

ストレージを変更する場合は[保存形式の仕様](docs/storage-format.md)とテストの固定バイト列を照合し、従来のファイルの扱いを明記します。置換に関わる変更では、途中失敗時も元のデータを取り出せることを確認します。調査中は DB と退避ファイルを保全し、実データを障害テストに使わないでください。スキーマ登録済みの DB は、閉じてから本体と、存在する `-schema`、`-rows`、`-terradb.wal` を一緒に保全します。

## レビューを依頼する

`git status --short` と差分を確認し、秘密情報や生成した DB、ロック、一時ファイル、退避ファイルを含めないでください。プルリクエストには対象 Phase、変更理由、確認手順、実行環境と結果、未確認の項目と理由を書いてください。保存形式に影響する場合は、既存データの扱いと失敗時の復旧方法も説明します。
