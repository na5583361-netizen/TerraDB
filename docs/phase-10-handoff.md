# Phase 10 引き継ぎ（v0.10.0）

[Phase 9 のマージ](https://github.com/na5583361-netizen/TerraDB/pull/10) `dfa825d` を基点に、`codex/phase-10-tcp-server-client` で開発した。[操作手順](tcp-guide.md)で起動し、[日本語の実習](learning/phase-10.md)で 2 接続から同じ在庫を読む。[通信仕様](tcp-protocol.md)・[設計](architecture.md#tcp-とセッション)・[復旧](recovery.md)

## 読む順序

| 変更 | 確認箇所 |
| --- | --- |
| `f014e1c` コマンドの共通化 | [コマンド](../cmd/terradb/command.go)の拒否と正常な応答を型で区別する。ローカルでも従来の表示を維持 |
| `8e917fa` 通信 | [フレーム](../internal/wire/frame.go)のサイズ検査と部分書き込み、[クライアント](../internal/wire/client.go)の期限と再送禁止 |
| `e4f0dad` 起動と同時接続 | [起動モード](../cmd/terradb/main.go)、[サーバー](../cmd/terradb/server.go)の接続管理、[クライアント](../cmd/terradb/client.go)のスクリプト中断 |
| `75f2b3f` 障害試験 | [応答の消失・保存障害](../cmd/terradb/tcp_failure_test.go)、[子プロセスでの WAL 復旧](../cmd/terradb/tcp_process_test.go) |
| `5842790`、`0cb015f` 終了処理 | レビューで、遅い相手に `EXIT` の応答を送る間も書き込み権が残ることを再現した。返信前に破棄するよう修正。送受信待ちの goroutine が終了することも検査 |

## 再現と検証

Debian 13 / Linux amd64、Go 1.26.12。実装前の `go test -count=1 ./...` は全 7 パッケージで成功。実装後は以下の結果を確認した。

- `gofmt -l .` は出力なし。`go vet ./...`、`go build ./...`、`git diff --check` は成功。
- `go test ./...`、`go test -count=1 ./...`、`go test -race -count=1 ./...` は全 8 パッケージで成功。`go test -count=1 -json ./...` で名前付きの成功を数えると基点の 214 件から 243 件へ増加。内訳は通常 146、サブテスト 68、ファズ対象 3、シード 26。失敗・スキップなし。
- `go test -cover ./...` の文カバレッジは `internal/wire` 95.5%、`cmd/terradb` 94.8%、`internal/storage` 89.7%。
- `go run ./cmd/terradb` で永続化と再起動後の取得、`-db :memory:` で取引の破棄を確認。別途ビルドした実行ファイルでサーバーとクライアントを別プロセスで起動し、一時 DB と動的ポートを使用。200 接続の前後で Linux の `/proc/PID/fd` はいずれも 9 件。SIGTERM 後に再起動し、確定済みのキーと行、未確定変更の破棄、ローカル CLI での再オープンを確認。
- Windows amd64 用の本体とテストを Linux でクロスビルドした。両 OS での実行結果は当該 PR の [GitHub Actions](https://github.com/na5583361-netizen/TerraDB/actions) を参照。子プロセス試験では Linux は割り込み、Windows は強制終了を使う。Windows の Race Detector、実機の電源断は未検証。

```sh
go test -count=1 -v ./internal/wire
go test -count=1 -v -run TestTCP ./cmd/terradb
go test -race -count=20 -cpu=1,4 -timeout=120s -run 'TestTCP(Concurrent|Sessions|ConnectionLimit|Exit|Frame|Storage)' ./cmd/terradb
go test -race -count=50 -run TestTCPShutdownJoinsWorkers ./cmd/terradb
go test -count=1 -v -run WAL ./internal/storage
```

並行試験は各 CPU 設定で 20 回、`testing/synctest` を使う終了試験は 50 回成功。応答消失は `net.Pipe` で受信を止めて送信期限を超えさせ、DB を開き直して確定行を確認した。サーバー起動時の WAL 試験では、一時 DB で公開済み・未反映のファイル状態を組み立てた。実際に確定処理の各段階で停止する試験は Phase 9 の `TestWALCrash` が担当する。

## Phase 11 への引き継ぎ

- Web 管理画面では空の結果、要求拒否、通信断による結果不明を区別する。TCP は人が読む CLI 表示を運ぶ。正常応答でもキーの値と未登録時の `NOT FOUND` が同じ表示になるため、表のデータを構造化して扱う方法を検討する。
- 利用者間で進行中の取引を共有しない。再接続は新しいセッションになる。応答のない更新を再送せず、対象を照合する。WAL は永続 SQL 行変更のみが対象。既存のファイル形式とロックは変更していない。
- ループバック限定で認証・暗号化はない。ブラウザーからの利用に必要なアクセス制御を別途設計する。現在は単一書き手、64 接続、要求 1 MiB、応答 4 MiB まで。通信期限は SQL の実行を中断しない。
