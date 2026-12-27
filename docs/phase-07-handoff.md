# Phase 7 開発引き継ぎ

TerraDB v0.7.0 の開発ブランチは `codex/phase-07-sql-executor`。[Phase 6 の PR #7](https://github.com/na5583361-netizen/TerraDB/pull/7) がマージ済みであることを確認し、`origin/main` の `3d8631c` から作成した。Go 標準ライブラリだけで SQL を入力から結果表示まで処理する。

## 動作を確かめる

[日本語の学習資料](learning/phase-07.md)の最初の例を、未使用のパスで試す。メモリ専用なら `go run ./cmd/terradb -db :memory:` を使う。永続モードなら `go run ./cmd/terradb -db users.db` で起動する。`age >= 21` は Alice だけを返し、更新・削除後の `SELECT * FROM users;` は ID 1、Takuya、21 の 1 行を返す。`EXIT` 後に同じファイルを開き、次の 3 文を入力する。

```sql
EXPLAIN SELECT name FROM users WHERE age >= 21 ORDER BY name LIMIT 10;
EXPLAIN DELETE FROM users WHERE id = 1;
SELECT * FROM users WHERE id = 1;
```

最初の計画は `TableScan(users)`、次は `PrimaryKeyLookup(users.id)` から始まる。`EXPLAIN` は削除を行わず、最後の検索で Takuya が返る。[結合テスト](../cmd/terradb/execute_test.go)の `TestSQLSessions` が同じ入力と再起動を検証している。

## 実装を読む順序

| コミット | 入口 | 設計上のポイント |
| --- | --- | --- |
| `16ff7f4` | [パーサー](../internal/sql/parser.go)・[スキーマ](../internal/schema/schema.go) | 型別名と制約、`NULL`、`EXPLAIN` を追加。列の型検査を共有し、既存の `DEFINE` は必須列のまま維持した。 |
| `9a16f10` | [行と主キー索引](../internal/storage/rows.go)・[保存](../internal/storage/schema.go) | 表の変更候補を作り、型と主キーを全行で検査して保存する。v1 本体と定義の形式は維持した。 |
| `2b45396` | [意味解析](../internal/executor/bind.go)・[計画](../internal/executor/plan.go)・[実行](../internal/executor/executor.go) | 先に名前と型を検査する。主キーの等号条件で候補を絞れる場合も条件全体を再評価する。 |
| `2d9e916` | [CLI](../cmd/terradb/sql.go)・[表表示](../cmd/terradb/table.go)・[CI](../.github/workflows/ci.yml) | 直接の SQL 入力、任意の `SQL` 接頭語、表表示、再起動を含む操作例。 |
| `d9e9d7f` | [コマンドの読み取り](../cmd/terradb/command_reader.go)・[保存テスト](../internal/storage/rows_test.go) | 複数行の定義の誤りでキーを書き換えない。Windows のロックと検証の順序を修正した。 |

## 検証結果

Debian 13、Linux amd64、Go 1.26.12 で実施。変更前の `3d8631c` で `go test -count=1 ./...` が全 6 パッケージで成功した。以下の通常検証は実装コミット `d9e9d7f` で行った。

| コマンド | 結果 |
| --- | --- |
| `gofmt -l .`、`go vet ./...`、`go build ./...` | 整形差分なし。静的解析とビルド成功 |
| `go test ./...`、`go test -count=1 -cover -json ./...` | 全 7 パッケージ成功。通常テスト関数 115 件、サブテスト 43 件、ファズテスト 3 件とシード 23 件。失敗・スキップ 0 件 |
| `go test -race -count=1 ./...` | Linux の全 7 パッケージで成功 |
| `go run ./cmd/terradb`、`go run ./cmd/terradb -db :memory:` | テスト用の新規ディレクトリで既定パスへの保存・再起動・再検索を確認。メモリ専用でも操作例、NULL 判定、重複拒否を確認 |
| `GOOS=windows GOARCH=amd64 go build ./...`、`GOOS=windows GOARCH=amd64 go test -c -o "$outdir/" ./...` | Windows amd64 向け本体と全テストのクロスビルドに成功。`outdir` は専用の出力先 |

ステートメントカバレッジは実行エンジン 99.6%、CLI 94.3%、ストレージ 88.3%、SQL 解析・スキーマ・B+ 木は各 100%。`kv.Store` は型エイリアスで計測対象の文がない。

開発中には次のファズテストも実行し、いずれも失敗なし。回数はその実行で記録した値である。

```sh
go test -run='^$' -fuzz='^FuzzLexer$' -fuzztime=10s -parallel=2 ./internal/sql
go test -run='^$' -fuzz='^FuzzParse$' -fuzztime=10s -parallel=2 ./internal/sql
go test -run='^$' -fuzz='^FuzzRowSnapshot$' -fuzztime=25s -parallel=3 ./internal/storage
```

字句解析 360,513 回、構文解析 313,988 回、行ファイル 823,271 回。行ファイルでは入力に CRC32 を付け直して内部の長さや型の検査にも到達させ、正常と判断したデータが再エンコードで元に戻るか調べた。

[最初の CI](https://github.com/na5583361-netizen/TerraDB/actions/runs/52041816754) では Windows でテストがロック中の本体を別ハンドルから読めなかった。クローズ後に全バイトを照合するよう直し、[修正後の CI](https://github.com/na5583361-netizen/TerraDB/actions/runs/52071207370) は Ubuntu と Windows の両方で成功した。整形、静的解析、通常テスト、ビルド、CLI のプロセスをまたぐ検証を含む。Windows でのレース検査とファズテスト、実機での電源断試験は実施していない。

## 旧版との照合と障害時の注意

- Linux で `61402e3`、`4644e24`、`09e02fa`、`6417a29`、`3d8631c`（v0.2.0〜v0.6.0）の各版と v0.7.0 を同じ Go でビルドし、各組で新しいテスト用 DB を使った。起動試行 254 回とロック保持用 10 プロセスで、全キーと値、範囲検索、統計、定義、SQL 行を確認した。本体・定義・行は別途組み立てたバイト列と照合した。
- 各組で 190 キーを残して v0.7.0 の `COMPACT` で本体が 4,701 から 4,643 バイトになった。旧版からの更新・削除、v0.3.0 以降での再整理、v0.5.0 以降での `DEFINE` 追加を経て、v0.7.0 で行、制約、主キー変更後の再検索を確認した。NUL や不正 UTF-8 を含むキー、表と同名のキーも対象にした。
- 各組の本体・定義・行のコピーを空、切断、CRC 不一致、未知バージョンにした計 60 件をすべて起動時に拒否し、ファイルの全バイトを維持した。新旧版間の同時オープンを両方向で拒否し、本体の退避名からの復旧も確認した。
- **バックアップは DB を閉じて `PATH`、`PATH-schema`、`PATH-rows` のうち存在するファイルを一緒に保全する。** 行ファイルを紛失しても旧版の DB と区別できない。定義の切り替え中に停止した場合は、[保存形式と復旧手順](storage-format.md#表の作成削除が中断したとき)に従い、v0.7.0 で開き直す。

## 制約と次の段階

`UPDATE` と `DELETE FROM` の実行には `WHERE` が必要。主キーに対する単一値の等号条件が必須のときだけ、B+ 木を使用する。`ORDER BY` はメモリ上の安定ソートで、主キーの範囲検索や副索引は未対応。対応範囲は[SQL 文法](sql-grammar.md)にまとめた。

全表の行を保持し、変更時に対象表の検証と索引再構築、永続モードでは行ファイル全体の置換を行う。1 DB につき合計 1,048,576 セル、行ファイル相当のサイズで 64 MiB まで。複数文のコミット・ロールバックは [Phase 8](roadmap.md) の課題で、現在の中断対策は表の作成・削除に必要なファイルの切り替えに限られる。
