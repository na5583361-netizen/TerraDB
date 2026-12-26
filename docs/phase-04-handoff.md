# Phase 4 開発引き継ぎ

TerraDB v0.4.0 の変更を、[Phase 3](phase-03-handoff.md) が反映された `4644e24` を基点に整理した。実装の最終コミットは `dd773e7`。動作原理と測定条件は[学習資料](learning/phase-04.md)、ファイルの扱いは[設計書](architecture.md)と[保存形式 v1](storage-format.md)を参照。

次のチャットでテーブル・スキーマ管理を始める場合は、[Phase 5 開始用プロンプト](phase-05-prompt.md)を使える。開始時に [PR #5](https://github.com/na5583361-netizen/TerraDB/pull/5) のマージ状況を確認する。

## 変更を読む順序

| 段階 | 変更箇所 | 確認する判断 |
| --- | --- | --- |
| 1. 独立実装 | `1441111` [tree.go](../internal/bptree/tree.go)・[delete.go](../internal/bptree/delete.go) | 内部ノードは最大 32 分岐。右の部分木の最小キーを境界とし、リーフの `next` で昇順に走査する。 |
| 2. テスト・測定 | `5cc093e` [tree_test.go](../internal/bptree/tree_test.go)・[benchmark_test.go](../internal/bptree/benchmark_test.go) | 子ポインタから木を検証し、リーフリンクと独立に順序を確認する。同じデータで完全一致と範囲検索を分けて測定する。 |
| 3. DB 統合 | `05475dd` [db.go](../internal/storage/db.go)・[compact.go](../internal/storage/compact.go) | 永続モードは位置、メモリ専用モードは値を格納する。起動時の再生と追記・同期後の更新が `apply` を共有する。 |
| 4. CLI 統合 | `dd773e7` [command.go](../cmd/terradb/command.go)・[CI](../.github/workflows/ci.yml) | `RANGE start end` は両端を含み、Go の文字列比較順で 1 行ずつ出力する。逆順と該当なしは `(empty)`。 |

## 確認した環境と結果

Linux amd64、Go 1.26.12 で実行した。以下のコマンドはリポジトリのルートで使う。引数なしの CLI は作業ディレクトリの `terradb.db` を開くため、検証には未使用のパスを用意する。

| コマンド | 結果 |
| --- | --- |
| `gofmt -l .`、`go vet ./...`、`go build ./...` | 整形差分なし、解析とビルド成功 |
| `go test ./...`、`go test -count=1 -cover -json ./...` | テスト関数 52 件、サブテスト 39 件が成功。失敗・スキップ 0 件 |
| `go test -race -count=1 ./...` | 全パッケージで成功 |
| `go run ./cmd/terradb`、`go run ./cmd/terradb -db :memory:` | 起動、更新、範囲検索と終了を確認。ファイル利用時は整理前後も照合 |
| `GOOS=windows GOARCH=amd64 go build ./...`、`GOOS=windows GOARCH=amd64 go test -c -o "$outdir/" ./...` | Windows amd64 向け本体とテストのクロスビルド成功。`outdir` は出力用ディレクトリ。ローカルでは Windows 上での実行は行っていない |

ステートメントカバレッジは B+ 木 100%、CLI 89.4%、ストレージ 83.4%。`kv.Store` は型エイリアスのため計測対象の文がなく、既存のテストは引き続き実行した。Linux では CI の 3 プロセスの CLI 手順、両言語の README と学習資料の入力例も確認した。

### GitHub Actions での実行

Phase 4 の実装を含む `be6f66c` で、[PR の CI](https://github.com/na5583361-netizen/TerraDB/actions/runs/51907498962) と [push の CI](https://github.com/na5583361-netizen/TerraDB/actions/runs/51907453634) が成功した。Ubuntu と Windows の各ランナーで整形、静的解析、テスト、ビルドを実行し、CLI を 3 回起動してコンパクションによるファイルの縮小と整理前後・再起動後の範囲検索も確認した。

## 旧版との相互運用

Go 1.26.12 で各版の CLI をビルドし、同じテスト用 DB を 1 プロセスずつ順に開いた。

1. v0.2.0（`61402e3`）で 1,504 キーを登録し、v0.3.0（`4644e24`）で更新・削除した。v0.4.0 の `GET`、`KEYS`、`COUNT` と範囲検索を参照データに照合した。
2. v0.4.0 でさらに 1,000 回の更新・削除を試し、`COMPACT` を実行した。有効キーは 1,188 件で、ファイルは 141,546 バイトから 46,444 バイトになった。整理前後と再起動後で全キーの検索結果が一致し、旧 2 版でも読み取れた。
3. v0.3.0 から追記し、同版での整理前後に v0.4.0 で再び照合した。読み取りだけの各セッションではファイル本体の全バイトが一致した。

## 残る制約

木は毎回全履歴から再構築する。永続モードの `RANGE` では該当レコードごとに読み出しと検証が発生する。途中で失敗したら既に表示された行だけで結果を確定しない。ファイルの同時利用と電源断時の完全な復旧には引き続き対応していない。整理が中断した場合は[復旧手順](storage-format.md#コンパクション中断時の復旧)を参照。
