# Phase 6 開発引き継ぎ

TerraDB v0.6.0 の開発ブランチは `codex/phase-06-sql-parser`。[Phase 5 の PR #6](https://github.com/na5583361-netizen/TerraDB/pull/6) がマージ済みであることを確認し、`git fetch origin` 後の `origin/main`（`6417a29`）から作成した。SQL を解析して AST を確認できる。SQL 実行は Phase 7 の予定。

## 実装を読む順序

| コミット | 入口 | 確認する点 |
| --- | --- | --- |
| `e4f3245` | [字句解析](../internal/sql/lexer.go)・[テスト](../internal/sql/lexer_test.go) | UTF-8 のバイト位置と行・桁、キーワードと識別子の区別、引用符、符号付き整数、比較演算子。 |
| `4f78201` | [AST](../internal/sql/ast.go)・[文の解析](../internal/sql/parser.go)・[条件式](../internal/sql/condition.go)・[テスト](../internal/sql/parser_test.go) | `Parse` は 1 文を受け取り、成功時は `Statement`、失敗時は `nil` と `*sql.Error` を返す。識別子の判定は `schema.ValidName` と共有。 |
| `c753ee3` | [CLI](../cmd/terradb/sql.go)・[結合テスト](../cmd/terradb/sql_test.go)・[CI](../.github/workflows/ci.yml) | `LEX` と `PARSE` は DB を引数に取らない。文法エラー後は入力を継続し、出力エラー時は停止する。 |
| `ce3fe84` | [追加した文法](sql-grammar.md)・[解析テスト](../internal/sql/parser_test.go)・[字句テスト](../internal/sql/lexer_test.go) | `DROP TABLE`、`IS NULL`・`IS NOT NULL`、複数列の `ORDER BY`、`LIMIT`、SQL 本文のサイズ制限と字句解析のファズテストを追加。 |

[SQL 文法](sql-grammar.md)に入力規則を、[設計書](architecture.md#sql-の解析と-ast)に設計判断を、[日本語の学習資料](learning/phase-06.md)に AST の図と入力例をまとめた。`go run ./cmd/terradb -db :memory:` で次の順に確認できる。

```text
LEX SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;
PARSE SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;
PARSE SELECT 気温, FROM 測定;
PARSE CREATE TABLE 測定 (気温 INT);
PARSE DROP TABLE 測定;
TABLES
COUNT
EXIT
```

`>=` は 1 個の演算子、`18` は `INT` の値となる。`orderBy` に `name` の昇順、`limit` に 10 が入る。列リストの末尾にカンマがあると 12 桁目の `FROM` でエラーになる。その後も `CREATE TABLE` と `DROP TABLE` は AST を返し、`TABLES` は `(empty)`、`COUNT` は `0` を返す。

## 検証結果

Debian 13、Linux amd64、Go 1.26.12 で実施。変更前の `6417a29` は `go test -count=1 ./...` が全 5 パッケージで成功した。文法追加前の `498c1c7` でも全 6 パッケージが成功した。以下は追加後の `ce3fe84` の結果。

| コマンド | 結果 |
| --- | --- |
| `gofmt -l .`、`go vet ./...`、`go build ./...` | 整形差分なし。静的解析とビルドに成功 |
| `go test ./...`、`go test -count=1 -cover -json ./...` | 全 6 パッケージで成功。通常テスト関数 89 件とサブテスト 39 件、ファズテスト 2 件とシード 19 件。失敗・スキップ 0 件 |
| `go test -race -count=1 ./...` | Linux で全 6 パッケージに成功 |
| `go test -run='^$' -fuzz='^FuzzParse$' -fuzztime=30s -parallel=4 ./internal/sql` | 1,089,668 回実行し、失敗なし。エラー位置、部分的な AST を返さないこと、2 文目の拒否も検証 |
| `go test -run='^$' -fuzz='^FuzzLexer$' -fuzztime=30s -parallel=4 ./internal/sql` | 1,061,179 回実行し、失敗なし。各トークンの位置が進むこと、原文との一致、入力終端までの確認 |
| `go run ./cmd/terradb`、`go run ./cmd/terradb -db :memory:` | 一時ディレクトリで既定パスの作成、再起動、解析前後のファイル一致とメモリ専用モードの独立性を確認。両 README と教材の CLI 例も確認 |
| `GOOS=windows GOARCH=amd64 go build ./...`、`GOOS=windows GOARCH=amd64 go test -c -o "$outdir/" ./...` | 本体と全テストを Windows amd64 向けにクロスビルド。`outdir` は新規の出力用ディレクトリ |

ステートメントカバレッジは SQL 100%、CLI 94.2%、スキーマ 100%、B+ 木 100%、ストレージ 86.8%。型エイリアスの `kv.Store` は計測対象の文なし。

[実装コミットの GitHub Actions](https://github.com/na5583361-netizen/TerraDB/actions/runs/52019835927) では、Ubuntu と Windows の両ランナーで整形、静的解析、通常テスト、ビルド、3 組の CLI 検証が成功した。複数プロセスでの範囲検索とコンパクション、`DROP TABLE` の解析後も再起動時に復元した定義が残ること、メモリ専用モードでの SQL 解析と構文エラー後の継続を確認した。Windows でのレース検査と長時間のファズテストは実施していない。

## 保存形式と互換性

- Linux で `61402e3`、`4644e24`、`09e02fa`、`6417a29`、`ce3fe84`（v0.2.0〜v0.6.0）を同じ Go でビルドした。テスト用 DB を使い、永続モード 56 プロセス、メモリ専用 2 プロセスで照合した。各版で更新・削除・再起動し、独立して組み立てた [v1](storage-format.md) 本体とスキーマの全バイト、キーと値、対応するコマンドの結果を比較した。解析の成功時とエラー時とも本体と定義は変化せず、未登録の状態ではスキーマファイルも作られなかった。
- v0.6.0 の `COMPACT` で本体は 6,733 バイトから 5,583 バイトへ縮小した。有効キー 184 件、スキーマ 65 バイトは維持された。その後も旧版で更新・整理し、最終状態は 182 キー、本体 5,503 バイト、3 表、スキーマ 87 バイトだった。
- 別のテスト用コピーでは、本体や定義の CRC 不一致、切断、未知の本体バージョン、空の本体、定義だけが残る場合の計 7 ケースで起動が拒否され、入力ファイルが変化しなかった。退避名からの本体復旧と、v0.2.0 および v0.5.0 と v0.6.0 の間で双方から同時オープンを拒否することも確認した。

## Phase 7 に残る仕事

`PARSE` は表や列の存在、重複、列数と値の対応、登録された型との一致を調べない。`WHERE` の評価、並べ替え、件数制限の適用、表の削除や行の保存も行わない。次の開発ではマージ状況と最新の `origin/main` を確認し、[スキーマ管理](phase-05-handoff.md)との接続、条件なしの更新・削除の扱い、既存の文字列キーと衝突しない行の保存方法を設計する。CLI の JSON は表示用で、ファイル形式には含めていない。
