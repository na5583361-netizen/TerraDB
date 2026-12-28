# Phase 11 引き継ぎ（v0.11.0）

[PR #11](https://github.com/na5583361-netizen/TerraDB/pull/11) の GitHub 上の状態は MERGED。マージコミット `6eaadd3` が `origin/main` の先頭で、Phase 10 の最終コミット `e2c8134` を含むことを確認して `codex/phase-11-web-admin` を作成した。

[起動と画面写真](web-guide.md) · [API](web-api.md) · [2 タブの実習](learning/phase-11.md) · [設計](architecture.md#web-管理画面とセッション) · [復旧](recovery.md)

## 変更を追う順序

| コミット | 入口と確認事項 |
| --- | --- |
| `11eb7a2` | [Session.View](../internal/executor/session.go) と [RowPage](../internal/storage/rows.go) で自分に見える行を取得する。キーの登録条件や整理結果は DB のロック内で処理する。 |
| `f5303d4` | [HTTP の境界](../internal/web/server.go)、[セッション](../internal/web/sessions.go)、[操作](../internal/web/operations.go)、[画面](../internal/web/static/)を読む。SQL エラーの位置、NULL、整数、キーの存在を区別する。 |
| `daa562e` | [起動処理](../cmd/terradb/server.go)で両方のポート確保と終了待ちを行う。[子プロセス試験](../cmd/terradb/web_test.go)で WAL 復旧、TCP との同時操作、異常終了時の動きを確認する。 |
| `358a99e` | [任意の E2E テスト](../scripts/web_e2e.py)で一時 DB を作り、2 タブで操作する。印刷したデータやトークンを含む実利用画面を撮影する必要はない。 |

## 実行記録

Debian GNU/Linux 13、amd64、Go 1.26.12。実装前の `go test -count=1 ./...` は全 8 パッケージで成功。以下は実装後の結果。

- `gofmt -l .` は出力なし。`go vet ./...`、`go build ./...`、`git diff --check` は成功。
- `go test ./...`、`go test -count=1 ./...`、`go test -race -count=1 ./...` は全 9 パッケージで成功。既存のファズ対象とシードを通常のテストとして実行。新たなファズ入力の生成は行っていない。
- `go test -count=1 -json ./...` のうち Test 名がある pass を集計した。名前の先頭が Fuzz かどうか、名前に / を含むかどうかで 4 区分に分けた。パッケージ単位の成功は除外。Phase 10 の記録とパッケージ名・テスト名の組を比較し、欠落なし。失敗・スキップなし。
- `go test -cover ./...` の文カバレッジは web 94.5%、cmd/terradb 95.7%、storage 89.8%、executor 97.4%、wire 95.5%、bptree・schema・sql 各 100%。kv は対象文なし。`go test -coverprofile=coverage.out ./...` と `go tool cover -func=coverage.out` で合計 94.4%。JavaScript は集計対象外。
- `go run ./cmd/terradb` は作業ディレクトリを一時領域に切り替えて日本語の値を登録し、終了・再起動して同じ値を取得。`-db :memory:` の初期件数、既存 CI の複数プロセスでの CLI 検査も成功。
- Linux から `GOOS=windows GOARCH=amd64 go build ./...` と同じ環境で `go test -c -o 出力ディレクトリ/ ./...` を実行し、本体と 9 パッケージのテストのクロスビルドに成功。Ubuntu と Windows での実行は [GitHub Actions](https://github.com/na5583361-netizen/TerraDB/actions/workflows/ci.yml) の該当コミットを参照。

| 基点 | 通常 | サブテスト | ファズ対象 | シード | 計 |
| --- | ---: | ---: | ---: | ---: | ---: |
| Phase 10 | 146 | 68 | 3 | 26 | 243 |
| Phase 11 | 173 | 101 | 3 | 26 | 303 |

## ブラウザーで再現する

任意のテストにだけ Python 3、Playwright、Chromium が必要。Linux では Python 3.12、Playwright 1.62.0、Chromium 156.0.8078.79 のヘッドレス実行で確認した。リポジトリのルートで次を実行する。PATH に chromium がない場合は Playwright の Chromium を使う。末尾に出力ディレクトリを指定したときだけ画面写真を保存する。

```sh
python3 scripts/web_e2e.py
```

- 一時 DB とループバックの動的ポートを使用。5 画面を切り替え、行・定義・ページ送り、Ctrl+Enter、複数行 SQL、履歴、EXPLAIN、確認ダイアログ、COMPACT を確認。HTML タグをテキストとして表示し、整数の最大値、NULL と文字列、空値と未登録、日本語・改行・空白を検証した。
- 同じブラウザーの第 2 タブで、確定前の行が見えず確定後に見えることを確認。取り消し、キーの検索・範囲指定・取得・登録・更新・削除、終了と再接続も成功。明暗両テーマと幅 320、390、768、1024、1320 px を確認。コンソールには意図した SQL 構文エラーの 422 と DROP 確認の 409 のみ。未処理の JavaScript 例外なし。
- 初回の 2 タブ試験では Playwright の単一ページ用 API から 2 枚目を作れなかった。ブラウザーコンテキストを明示して再実行し、全項目を確認した。Windows 上のブラウザー、Firefox、Safari、実機のモバイル端末は未検証。

## レビューで確認した境界

- 大きな行で応答が上限を超えると表定義まで見られなかったため、`schemaOnly` を追加し、同じ表で行取得が 422、定義取得が 200 になることを検証した。
- 終了処理で最後の DB 操作を解放する前に保存障害を通知する順序にした。`OPTIONS *` も標準の自動応答を止め、ポリシーを通す。タブ終了通知が来ない場合を含む期限切れ、処理中の切断、待機中の接続、DB の再オープンを検査した。
- [通信試験](../internal/web/http_test.go)では COMMIT 処理後の応答書き込みだけを失敗させ、再起動後に確定行が 1 行あることを確認した。応答がなければ自動再送せず、結果を照合する。WAL は永続 SQL 行変更のみが対象。既存の保存形式と TCP v1 は変更していない。OS 障害・電源断や Windows の Race Detector は未検証。

## Phase 12 に残すこと

表示件数が少なくても SQL の走査・整列やキー一覧の作成には大きな領域が必要になる。条件をそろえて DB 内部の処理時間、JSON のサイズと変換時間、ブラウザー描画、同時読み取りと書き手の待ちを分けて測定したい。Phase 11 では性能比較を行っていない。認証・TLS のないローカル学習用であり、公開サーバーとして使わない。
