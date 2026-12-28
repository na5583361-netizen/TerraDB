# v0.12.0 公開前チェックリスト

[検証記録と残課題](phase-12-handoff.md) · [性能の再現](performance.md) · [開発手順](../CONTRIBUTING.md) · [CI](../.github/workflows/ci.yml)

Phase 12 の範囲は開発版の検証まで。以下は候補コミットごとに繰り返す手順で、タグ付け、リリース作成、外部配布は含まない。

## 1. 対象を固定する

- [ ] `git status --short --branch`、`git rev-parse HEAD`、`go version`、`go env GOOS GOARCH` を記録する。Go 1.26.0 以上を使う。DB、ログ、プロファイル、バイナリ、セッション情報が差分に入っていないことを確認する。
- [ ] [開発手順](../CONTRIBUTING.md)に従って整形、vet、テスト、カバレッジ、ビルドを確認する。Linux で Race Detector を実行する。最終コミットの Ubuntu と Windows の CI で再起動を含む検査に成功したか確認する。
- [ ] [性能表](performance.md)の測定条件と値・順序・件数の検査を確認する。共有 CI で処理時間に固定の合否基準を設けない。

## 2. ソースツリー外で起動する

信頼できるローカル環境で、ハードリンクを使え、空き容量の十分な一時領域を選ぶ。各 OS でリポジトリのルートから実行する。HTML、CSS、JavaScript はバイナリに含まれる。起動に Python や Playwright は不要。

**Linux（Bash）**

```sh
dir=$(mktemp -d) &&
go build -o "$dir/terradb" ./cmd/terradb &&
cd "$dir" &&
./terradb -db trial.db
```

**Windows（PowerShell）**

```powershell
$dir = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid().ToString())) -ErrorAction Stop
go build -o (Join-Path $dir.FullName 'terradb.exe') ./cmd/terradb
if ($LASTEXITCODE -ne 0) { throw 'build failed' }
Set-Location -LiteralPath $dir.FullName -ErrorAction Stop
.\terradb.exe -db trial.db
```

- [ ] `TerraDB v0.12.0` の表示後に以下を入力する。更新を確定した後、次の取引は未確定のまま終了する。

```text
SET k27 sample
CREATE TABLE sample (id INT PRIMARY KEY, n INT NOT NULL)
INSERT INTO sample VALUES (1,1)
BEGIN
UPDATE sample SET n=2 WHERE id=1
COMMIT
BEGIN
UPDATE sample SET n=3 WHERE id=1
EXIT
```

- [ ] 同じ作業ディレクトリで Linux は `./terradb -db trial.db`、Windows は `.\terradb.exe -db trial.db` で再起動する。`GET k27` が `sample`、`SELECT n FROM sample WHERE id=1` が 1 行で値は 2。`EXIT` で閉じる。
- [ ] 下表のコマンドで **1 プロセス** を起動する。表示された HTTP URL を同じマシンのブラウザーで開き、[管理画面](web-guide.md)で表の件数、キーの一覧と値を確認する。別の端末で同じディレクトリから [TCP クライアント](tcp-guide.md)を起動する。実行ファイル名の後に `-client -addr 127.0.0.1:PORT` を付け、`PORT` はサーバーに表示された TCP のポートに置き換える。同じ SELECT で値を確認する。

| OS | サーバーの起動 |
| --- | --- |
| Linux | `./terradb -db trial.db -server -addr 127.0.0.1:0 -web -web-addr 127.0.0.1:0` |
| Windows | `.\terradb.exe -db trial.db -server -addr 127.0.0.1:0 -web -web-addr 127.0.0.1:0` |

- [ ] クライアントの `EXIT`、画面の「セッションを終了」、サーバーの Ctrl+C の順で終了し、プロセスの終了を待つ。同じパスで CLI を再起動して再度読み、`EXIT` で閉じる。任意の画面試験はリポジトリのルートで `python3 scripts/web_e2e.py` を実行する。

## 3. 更新と復元を試す

リポジトリのルートで `go test -count=1 -run '^TestStandaloneRestore$' -v ./cmd/terradb` を実行すると、単体ビルド、WAL を含むテスト用 DB の復元、埋め込みファイルの HTTP 取得、更新、再起動、再復元を確認できる。Windows ではテストがサーバーを強制終了する。Ctrl+C の確認と旧版からの移行は別途行う。

1. **停止して保全する。** 旧版の全プロセスを終了する。専用ディレクトリを丸ごと別の場所に複製し、ファイル名と内容の一致を確認する。`PATH`、`PATH-schema`、`PATH-rows`、`PATH-terradb.wal` のうち存在するものすべてと、残る一時・退避ファイルを同一世代で保つ。行ファイルの欠落は空の旧 DB と区別できない。バックアップ自体は起動に使わない。
2. **複製で更新する。** 正常終了した v0.11.0 のテスト用 DB から、保全用とは別に作業用コピーを作る。v0.12.0 で開き、`KEYS` と `GET`、`DESCRIBE` と主キー検索を旧版の結果と比べる。行の確定、キーの上書き、`COMPACT`、再起動を試す。[本体・定義・行](storage-format.md)、[WAL v1](wal-format.md)、[TCP v1](tcp-protocol.md)、[Web API](web-api.md) の形式変更はない。
3. **復元を確認する。** すべて閉じてから、保全用一式をさらに別の空の場所に復元し、更新前の値が読めるか調べる。更新後のデータは別途保全し、異なる世代のファイルを混ぜない。
4. **障害時は自動再送を止める。** COMMIT の応答が失われても確定していることがある。停止・保全後、[WAL 復旧手順](recovery.md)に従い、v0.12.0 で同じパスを開き、各行を照合する。WAL が残る状態で旧版に戻さない。検証失敗時は原本を切り詰めず、正常なバックアップから別パスへ復元する。[整理中の停止](storage-format.md#コンパクション中断時の復旧)では退避を残し、一時ファイルを手動で採用しない。

## 4. 制約と確認が必要な環境

- 認証・TLS はない。Web と TCP はループバック限定。外部公開やポート転送を行わない。同じ DB を複数プロセスで直接開かない。書き手は 1 セッション。Web 要求は 1 MiB、応答は 4 MiB、SQL 結果表示は 100 行まで。
- WAL は永続モードの SQL 行変更に限る。Key-Value、DDL、COMPACT は対象外。Windows では親ディレクトリを同期しない。電源断・OS 障害・媒体破損からの完全な復旧は保証しない。
- クロスビルド、Windows CI、Windows 実機での画面・Ctrl+C・更新と復元の試験は個別に記録する。Linux の Chromium や Race Detector の結果を他の環境へ転用しない。
