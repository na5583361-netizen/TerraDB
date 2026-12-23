# TerraDB

[English](README.md) · [設計書](docs/architecture.md) · [ロードマップ](docs/roadmap.md) · [変更履歴](CHANGELOG.md)

TerraDB は、Go でデータベースエンジンを基礎から作り、内部構造を学ぶプロジェクトです。**Phase 1（v0.1.0）** では、文字列を扱うインメモリ Key-Value DB と CLI を Go 標準ライブラリだけで実装しました。

起動するたびに空の状態から始まります。**終了するとすべてのデータが失われます。** 永続化と SQL は今後の開発項目です。

## 使ってみる

Linux または Windows で Go 1.26.0 以上を用意し、リポジトリのルートで実行します。

```sh
go run ./cmd/terradb
```

`TerraDB v0.1.0` と表示されたら、以下を貼り付けてください。同じセンサーの測定値を 2 回書き込んでも、キーは 1 件です。

```text
SET sensor:1 23.5 C
SET sensor:1 24.0 C
GET sensor:1
COUNT
EXIT
```

次の応答が返って終了します。

```text
OK
OK
24.0 C
1
```

## コマンド一覧

| コマンド | 応答 |
| --- | --- |
| `SET key value` | 登録または上書き後に `OK` |
| `GET key` | 値、未登録なら `NOT FOUND` |
| `DELETE key` | 削除できたら `OK`、未登録なら `NOT FOUND` |
| `EXISTS key` | `true` または `false` |
| `KEYS` | Go の文字列比較順に 1 行 1 キー、0 件なら `(empty)` |
| `COUNT` | 登録されているキーの数 |
| `HELP` | コマンドの使い方 |
| `EXIT` | セッションを終了。標準入力の終了（EOF）でも終了 |

1 行に 1 コマンドを入力します。コマンド名の大文字・小文字は区別せず、キーは区別します。キーと値には日本語を使えます。キーに空白は使えません。

`SET 挨拶 こんにちは 世界` のように、値に空白を含められます。キーの後の区切り空白は読み飛ばし、値の途中と末尾の空白は保持します。引用符はそのまま値に含まれます。値の省略や不正なコマンドには `ERR` で応答し、次の入力を受け付けます。

## 実装の見どころ

- [ストア](internal/kv/store.go) は内部の `map[string]string` でキーと値を管理します。空文字列と未登録を区別し、一覧を取得するときだけキーを並べ替えます。
- [CLI](cmd/terradb/main.go) が入力と出力を担当し、[コマンド処理](cmd/terradb/command.go) が引数を検証してからストアを操作します。
- `go test ./...` で[ストアのテスト](internal/kv/store_test.go)と [CLI のテスト](cmd/terradb/main_test.go)を実行できます。[GitHub Actions](.github/workflows/ci.yml) では Linux と Windows で整形、静的解析、テスト、ビルド、CLI の一連の操作を確認します。

[ロードマップ](docs/roadmap.md)では独自バイナリ保存、B+ 木、SQL、トランザクション、障害復旧を計画しています。将来は、別プロジェクトのクラウドストレージ TerraDrive でメタデータ管理に使うことも想定しています。

処理の流れは [Phase 1 の学習資料](docs/learning/phase-01.md)、手元での検証手順は[開発ガイド](CONTRIBUTING.md)を参照してください。

## ライセンス

[MIT](LICENSE)
