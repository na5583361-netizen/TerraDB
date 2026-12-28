# Phase 12 引き継ぎ（開発版 v0.12.0）

[測定条件・全 21 ケースの結果](performance.md) · [教材](learning/phase-12.md) · [公開前確認](release-checklist.md) · [設計](architecture.md#キー一覧のページ取得)

## 変更点

[PR #12](https://github.com/na5583361-netizen/TerraDB/pull/12) のマージを確認し、Phase 11 の `269b397` を含む `origin/main`（`91ba340452dbebec6be88aaffdf3ddffde175991`）から `codex/phase-12-performance-release-prep` を作成した。

| コミット | 読む場所 |
| --- | --- |
| `6c4481a` | [Web キー一覧と JSON](../internal/web/keys_benchmark_test.go)、[表と SQL](../internal/web/rows_benchmark_test.go) の比較、[既存 API の境界](../internal/web/operations_test.go)。動作を変える前の測定基準。 |
| `16781e5` | [B+ 木の KeyPage と From](../internal/bptree/tree.go)、[ロック内の総数とページ取得](../internal/storage/db.go)、[表示分の検査](../internal/web/operations.go)。 |
| `d941d81` | 開発版表示、[単体バイナリの復元試験](../cmd/terradb/standalone_test.go)。 |

1 万キーから先頭 25 件を返す際に `Tree.Keys` が割り当て総量の 98.92% を占めた。全件配列を省き、同じ条件で 196,366 → 4,037 ns/op、164,984 → 1,144 B/op、10 → 9 allocs/op（各 5 回の中央値）。HTTP やブラウザーはこの数値に含まない。部分一致では総数のため全範囲を検査する。JSON 変換、表ページ、SQL の整列は改善していない。索引単体の変動は実行順を入れ替えて再測定した。

## 検証記録

Debian GNU/Linux 13.7、amd64、Go 1.26.12。`/usr/bin/go` が別プログラムだったので公式 linux-amd64 アーカイブをチェックサム確認後に作業ツリー外へ展開し、PATH の先頭に設定。以下はローカルでの結果。

| 基準 | 通常 | サブテスト | ファズ対象 | シード | 成功 | 失敗 / スキップ |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `91ba340` | 173 | 101 | 3 | 26 | 303 | 0 / 0 |
| `d941d81` | 179 | 101 | 3 | 26 | 309 | 0 / 0 |

- `go test -count=1 ./...` と `go test -count=1 -json ./...` は前後とも 9 パッケージ成功。JSON は作業ツリー外に保存し、Test 名のある pass のみを `Fuzz` 接頭辞と `/` の有無で分類した。パッケージ単位の成功を除外し、パッケージ名とテスト名の組で照合。既存 303 件の欠落・未実行は 0。新しいファズ入力の生成は行っていない。
- `gofmt -l .` は出力なし。`go vet ./...`、`go test ./...`、`go build ./...`、`git diff --check`、[CI](../.github/workflows/ci.yml) の Bash 検査 6 本は成功。`go test -race -count=1 ./...` は前後とも成功。`TestStandaloneRestore` が中でビルドする配布想定のバイナリは通常ビルド。
- `go test -cover ./...`、`go test -coverprofile=coverage.out ./...` と `go tool cover -func=coverage.out` を使用（出力先はツリー外）。Go の文カバレッジは全体 94.4 → 94.5%、web 94.5 → 94.9%、storage 89.8 → 90.1%。cmd/terradb 95.7%、executor 97.4%、wire 95.5%、bptree・schema・sql 各 100% は同じ。kv は対象文なし。JavaScript は対象外。
- 追加した `TestKeyPage` で複数の葉、削除後の全開始位置、配列の独立性を確認。`TestKeyPages` と `TestKeyPageSizeLimits` は空配列、片側境界、検索後の offset、不正な UTF-8、JSON エスケープ前後の上限を検査。`TestKeyPageAfterReopen` と `TestConcurrentKeyPages` は整理・再起動、値を読めない状態、取引中の書き込み拒否、並行更新時の総数とページの整合性を検査。
- 既存試験で WAL 復旧、制約、取引分離、TCP と Web の同時利用、期限切れ、セッション・ファイル解放、応答消失、Host・Origin、要求制限を確認した。ローカル CLI、TCP v1、Web API、保存形式と同期手順を維持。永続 SQL 行の変更だけが WAL の対象。更新の応答が失われたら再送前に照合する。

## 起動、移行、復元

- 一時領域のソース複製で `go run ./cmd/terradb` を 2 回実行し、日本語の値を登録、EXIT、再起動、取得した。`-db :memory:` の初期件数は 0。
- Linux の旧版と新版を `go build -o 出力先 ./cmd/terradb` でビルドした。旧版で日本語の値を持つキー 28 件と主キー付きの表を作り、終了後にディレクトリを複製して各ファイルの内容を照合した。作業用コピーを新版で開き、KEYS、GET、DESCRIBE、主キー検索の結果が一致。取引の確定と未確定終了、再起動、キー更新、COMPACT、別パスへの復元、テスト用確定 WAL の反映・削除と再起動を確認した。
- ソースのないディレクトリで新版を起動し、動的なループバックポートで 1 つの DB を共有。Chromium で HTML・CSS・JS、キー 25 件と次の 3 件、日本語の値、ログアウトを確認。旧版・新版の TCP クライアントから同じ行を読み、サーバーを SIGINT で終了後に再オープンできた。
- `python3 scripts/web_e2e.py` は Python 3.12.14、Playwright 1.62.0、Chromium 156.0.8078.79 で成功。2 タブの分離、NULL と文字列、int64、未登録と空値、日本語・改行・特殊文字、HTML のテキスト表示、各画面幅を確認。意図した HTTP 422 と 409 のみ。起動にブラウザー試験用の依存関係は不要。
- Linux で `GOOS=windows GOARCH=amd64 go build ./...`、同条件の `go build -o terradb.exe ./cmd/terradb` と `go test -c -o 出力ディレクトリ/ ./...` が成功。本体と全 9 テストのクロスビルド。Windows 上の実行は [GitHub Actions](https://github.com/na5583361-netizen/TerraDB/actions/workflows/ci.yml) の対象コミットで確認する。単体試験は両 OS で一時領域に WAL を含む同じバックアップを 2 度復元し、静的ファイル配信と更新の独立性を検査する。Windows の子プロセス停止は強制終了。

## 見送った案と残課題

- 部分一致を 25 件で打ち切ると総数が変わる。ページをまたぐキャッシュには、書き込み時の無効化とメモリ上限の設計が必要。部分木ごとの件数管理は深いページに役立つが、分割・再配分・結合の更新規則が増える。今回は既存の索引と葉の長さを利用した。
- 検索条件の検査中も読み取りロックを持つ。長い文字列、複数の読み手と 1 書き手、待ち時間・成功数・競合拒否数は未測定。SQL の整列、永続化、通信・描画の費用は独立に測定する余地がある。
- Windows 実機のブラウザー・Ctrl+C・旧版からの移行、Windows の Race Detector、電源断、OS 障害は未検証。認証・TLS はなく外部公開しない。タグ付け、配布、リリースは本 Phase の対象外。
