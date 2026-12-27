# Phase 8 開発引き継ぎ

TerraDB v0.8.0 の専用ブランチは `codex/phase-08-transactions`。開始時点では [Phase 7 の PR #8](https://github.com/na5583361-netizen/TerraDB/pull/8) は未マージのドラフトだったため、その先端 `a3c9ec4` から分岐した。作業中にマージを確認し、ファイル内容が同一の `origin/main`（`8500ec2`）に Phase 8 のコミットを載せ直した。

## 最初に確認すること

[日本語の実習](learning/phase-08.md)で在庫を 8 冊と 2 冊から 5 冊ずつに移す。自分の更新途中には合計 7 冊が見える。`ROLLBACK` 後は元の 8 冊と 2 冊に戻る。制約違反後に文を修正して `COMMIT` し、再起動後も 5 冊ずつであることを確認する。複数利用者の動作は `go test -race -run TestConcurrentSessions -count=10 ./internal/executor` で試せる。

| コミット | 読む箇所 | 確認できること |
| --- | --- | --- |
| `9c6609d` | [SQL](../internal/sql/parser.go)・[文法](sql-grammar.md) | 制御文を解析し、従来の表名・列名を予約語にしない |
| `ccfe229` | [Tx と View](../internal/storage/transaction.go)・[保存](../internal/storage/rows.go) | 書き込み権と変更候補の分離、行と主キー索引の一括公開 |
| `21ae053` | [セッション](../internal/executor/session.go)・[実行](../internal/executor/executor.go) | 明示的な取引と自動コミット、文単位の読み取り、制約違反時の継続 |
| `9b8c745` | [CLI](../cmd/terradb/main.go)・[制御文のテスト](../cmd/terradb/transaction_test.go)・[CI](../.github/workflows/ci.yml) | 終了経路での破棄、保存失敗と応答失敗の違い、別プロセスでの再確認 |

## 設計判断とセルフレビュー

- **利用者間の分離**　`storage.DB` を共有し、利用者ごとに `executor.NewSession(db)` を作る。1 セッション内の呼び出しは直列。書き手は 1 つで、未確定の主キー変更は書き手自身にだけ見える。[並行テスト](../internal/executor/concurrency_test.go)で同時開始、他人の取引の終了拒否、自動コミット同士の競合、確定時に新旧の行が混ざらないことを確認した。
- **ロックと解放**　入力待ちの間は書き込み権だけを維持する。共有状態のロックを再取得しないよう、削除・統計・整理の内部呼び出しを確認した。`RANGE` のコールバックはロック外で実行する。`EXIT`、EOF、読み書きエラーで未確定の変更を捨て、次のセッションが書けることも確認した。
- **確定の境界**　[ストレージのテスト](../internal/storage/transaction_test.go)で、複数表の変更を 1 回で置換し、置換直前・直後のエラーでは書き込みを停止することを確認した。再起動後は前者で旧状態、後者で新状態を読めた。保存後の応答失敗でも確定済みの行が残る。成功応答がなければ[保存仕様の確認手順](storage-format.md#トランザクションの確定と失敗時の確認)に従う。
- **範囲**　既存表の `INSERT`、`UPDATE`、`DELETE FROM` が対象。複数ファイルにまたがる確定を避けるため、トランザクション中のキー更新、DDL、`DEFINE`、`COMPACT` は明示的に拒否する。検査エラーではその文だけを拒否する。成功済みの変更も取り消すには `ROLLBACK` を実行する。

## 検証結果

Debian 13、Linux amd64、Go 1.26.12 で検証した。着手前の `a3c9ec4` で `go test -count=1 ./...` が全 7 パッケージで成功した。以下は実装コミット `9b8c745` の結果。

| コマンド | 結果 |
| --- | --- |
| `gofmt -l .`、`go vet ./...`、`go build ./...`、`git diff --check` | 整形差分・検出事項なし、ビルド成功 |
| `go test ./...`、`go test -count=1 -cover -json ./...` | 全 7 パッケージ成功。通常テスト 126 件、サブテスト 49 件、ファズテスト 3 件とシード 26 件。失敗・スキップなし |
| `go test -race -count=1 ./...` | Linux の全パッケージで成功 |
| `go test -race -run 'TestConcurrentSessions\|TestRangeDuringTransaction' -count=50 -cpu=1,4 -timeout=120s ./internal/storage ./internal/executor` | CPU 設定 1 と 4 のそれぞれで 50 回成功。データ競合の検出・タイムアウトなし |
| `go run ./cmd/terradb`、`go run ./cmd/terradb -db :memory:` | テスト用の未使用パスで更新、取り消し、制約違反、確定、再起動、未確定終了後の検索を確認。メモリ専用でも行変更と制御エラーを確認 |
| `GOOS=windows GOARCH=amd64 go build ./...`、`GOOS=windows GOARCH=amd64 go test -c -o "$outdir/" ./...` | Windows amd64 向け本体と全テストを Linux でクロスビルド。`outdir` は専用出力先 |

[実装コミットの GitHub Actions](https://github.com/na5583361-netizen/TerraDB/actions/runs/52074018862) は Ubuntu と Windows の両方で成功した。両 OS で通常テストとビルド、CLI の再起動を含む一連の操作を実行した。CI のレース検査は Linux でのみ実行した。

Linux では次のファズテストも実施した。構文解析 411,036 回、行ファイル 407,943 回、字句解析 456,894 回で失敗なし。

```sh
go test -run='^$' -fuzz='^FuzzParse$' -fuzztime=10s -parallel=2 ./internal/sql
go test -run='^$' -fuzz='^FuzzRowSnapshot$' -fuzztime=10s -parallel=2 ./internal/storage
go test -run='^$' -fuzz='^FuzzLexer$' -fuzztime=10s -parallel=2 ./internal/sql
```

### 旧版との互換性

Linux で `61402e3`、`4644e24`、`09e02fa`、`6417a29`、`3d8631c`、`a3c9ec4`（v0.2.0〜v0.7.0）を `git archive` で別々に展開し、同じ Go でビルドした。各版と v0.8.0 の組ごとに新しい DB を用意した。

1. 旧版と交互に起動し、キーの追加・上書き・削除と、各版が対応する範囲検索・整理・定義追加・主キー変更を調べた。v0.8.0 では複数表の変更、取り消し、確定、未確定の終了を試した。全 6 組で v0.8.0 の `COMPACT` 後に本体が 2,005 から 1,874 バイトになった。
2. 独立に組み立てた本体・定義・行のバイト列と計 90 回照合した。空・切断・チェックサム不一致・未知バージョンのファイルを計 72 件拒否し、原本を変更しなかった。
3. CLI の起動試行は 257 回。別途、ロック保持用に 12 プロセスを起動し、新旧両方向の同時オープンを拒否した。未確定の更新を受け付けた後、`COMMIT` を送る前に強制終了した 6 件すべてでファイルが変化しなかった。

### 次の段階

[ACID の保証範囲](architecture.md#acid-の保証範囲)を参照。Windows でのレース検査とファズテスト、確定処理中の実プロセス強制終了、実機の電源断は未検証。WAL を使った異常終了時の原子性と永続性の検証は Phase 9 で行う。変更した表の全行と索引をメモリに保持し、永続モードの確定時に行ファイル全体を保存するコストも残る。

[設計書](architecture.md) · [ロードマップ](roadmap.md) · [学習資料](learning/phase-08.md)
