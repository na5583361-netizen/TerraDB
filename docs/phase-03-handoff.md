# Phase 3 開発引き継ぎ

対象は TerraDB v0.3.0。Go 標準ライブラリだけで構成した Key-Value DB で、Phase 3 の実装コミットは `8a46604`、比較元の Phase 2 は `61402e3`。B+ 木、SQL、トランザクション、WAL は未実装。

## 新しいチャットでの開始手順

1. リポジトリ `na5583361-netizen/TerraDB` のルートで現在地と未コミットの変更を確認する。未コミットの変更を上書きしない。
2. `main` に Phase 3 が反映済みならその最新版を使う。未反映の場合は `codex/phase-03-compaction` にこの資料と実装がある。履歴をまとめてマージした場合はファイルの内容でも確認する。
3. [AGENTS.md](../AGENTS.md)、[README](../README.md)、[日本語版](../README.ja.md)、[設計](architecture.md)、[保存形式と復旧手順](storage-format.md)、[ロードマップ](roadmap.md)と既存の Go コードを読む。
4. [開発ガイド](../CONTRIBUTING.md)の検証を行ってから、依頼された Phase の範囲で作業する。自動マージ・リリースは行わない。

```sh
git status --short --branch
git log -1 --oneline
git fetch origin
git branch -r --contains 8a46604
go version
go test -count=1 ./...
```

必要な環境は Linux または Windows と Go 1.26.0 以上。外部 DB や認証情報は起動・テストに不要。ファイルの置換にはハードリンクを使えるローカルディレクトリが必要。テストデータには `t.TempDir()` を使い、DB ファイルとその付随ファイルをコミットしない。

## 実装済みの機能と判断

| 機能 | 判断と理由 | 変更時の確認先 |
| --- | --- | --- |
| ファイル位置の索引 | `map[string]int64` に最新の SET の開始位置を保持する。値が大きくても全件を常駐させずに済む。 | [db.go](../internal/storage/db.go) の `rebuild`、`persist`、`Get` |
| ディスクからの取得 | `Get` は値・存在・エラーを返す。CRC32 やキーの不一致、読み取り失敗を未登録と区別する。 | [command.go](../cmd/terradb/command.go)、[recovery_test.go](../internal/storage/recovery_test.go) |
| 手動の整理 | `COMPACT` は全レコードを検査し、最新かつ有効な SET だけを元のファイル順で残す。形式 v1 のまま置換して索引を作り直す。 | [compact.go](../internal/storage/compact.go)、[compact_test.go](../internal/storage/compact_test.go) |
| 置換時の保護 | 一時ファイルを同期し、置換の前後で全キーと値を比較する。置換中は元ファイルをハードリンクで残し、パスのロックを維持する。 | [recovery.go](../internal/storage/recovery.go)、[復旧表](storage-format.md#コンパクション中断時の復旧) |
| 統計 | `STATS` で現在の件数、実ファイル長、最後の整理前後の長さを表示する。前後の長さはセッション限定。 | [stats.go](../internal/storage/stats.go)、[CLI テスト](../cmd/terradb/persistence_test.go) |

## 検証記録

Linux amd64、Go 1.26.12 で実行。実装コミットの [GitHub Actions](https://github.com/na5583361-netizen/TerraDB/actions/runs/51901006186) では Linux と Windows の両方で整形、静的解析、テスト、ビルド、3 プロセス間の CLI 検証が成功した。

| 検証 | 結果 |
| --- | --- |
| `gofmt -l .`、`go vet ./...`、`go build ./...` | 整形差分なし、解析とビルド成功 |
| `go test -count=1 -cover ./...` | テスト関数 43 件、サブテスト 30 件が成功。失敗・スキップ 0 件 |
| ステートメントカバレッジ | CLI 89.1%、ストレージ 84.2%、メモリストア 100% |
| `go test -race -count=1 ./...` | Linux の全パッケージで成功 |
| 置換中断と再起動 | 置換前、置換直後、本体名欠損から復旧。新旧不一致や壊れた退避では自動採用せず停止 |
| 一時ファイルへの書き込み失敗 | Linux で子プロセスのファイルサイズ制限を使って再現。原本の全バイトが一致し、再起動して元の値を取得できた |

### ファイル長の実測

Linux amd64 で新規の DB を使った。サイズはファイル本体のバイト数で、ディスクの割り当て量やメモリ消費量は測っていない。

| 入力 | 整理前 | 整理後 | 有効キー |
| --- | ---: | ---: | ---: |
| [学習資料の例](learning/phase-03.md) | 88 B | 40 B | 2 |
| 10,000 回の SET と 500 回の DELETE | 342,006 B | 16,506 B | 500 |

大きい例では Phase 2 の CLI で履歴を作成した。Phase 3 の整理前後、再起動後、Phase 2 で再び開いたときに、全 1,000 キーの GET、KEYS、COUNT が期待値と一致した。さらに 2 回整理しても内容は同一で、旧版から追記した日本語の値を新版で取得できた。両バージョンは順番に実行し、同時には開かない。

同じ入力とサイズを現在の CLI で再現する Bash の例を示す。毎回未使用の一時ディレクトリで実行する。

```bash
dir=$(mktemp -d) || exit 1
db="$dir/measure.db"
{
  for round in {0..9}; do
    for i in {0..999}; do
      printf 'SET sensor:%04d reading %d\n' "$i" "$round"
    done
  done
  for i in {0..998..2}; do
    printf 'DELETE sensor:%04d\n' "$i"
  done
  printf 'STATS\nCOMPACT\nSTATS\nEXIT\n'
} | go run ./cmd/terradb -db "$db" > "$dir/session.txt"
tail -n 13 "$dir/session.txt"
printf 'GET sensor:0000\nGET sensor:0001\nCOUNT\n' | go run ./cmd/terradb -db "$db"
```

最後の応答は順に `NOT FOUND`、`reading 9`、`500`。各更新が同期を待つため、実行時間は環境に依存する。

## 残課題と次の Phase の境界

- 起動は全履歴を走査し、`KEYS` は呼び出すたびにソートする。索引はメモリ上に再構築される。現在の索引そのものをファイルには保存していない。
- コンパクションは手動・同期処理。作業中の追記はできず、新しいファイルを置く空き容量が必要。同時書き込み、旧版との同時利用、ネットワークファイルシステムには対応しない。
- 電源断時の完全な復旧は未保証。中断したら元のパスと付随ファイルを保全し、[復旧手順](storage-format.md#コンパクション中断時の復旧)に従う。CRC32 は完全なレコード単位の消失を検出できない。
- 次の計画は Phase 4 の B+ 木。実装に進む際は既存の完全一致検索に加え、分割後の範囲検索をソートした参照データと比較する。更新・削除、整理後に変わるファイル位置、再起動後の再構築、形式 v1 との互換性を維持する。ページ形式や永続索引の採否は未決定。
