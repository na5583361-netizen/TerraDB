# TerraDB 開発ガイド

## 開発を始める

Linux または Windows に [Go](https://go.dev/dl/) 1.26.0 以上をインストールします。現在は標準ライブラリだけで動くため、外部 DB や認証情報は不要です。リポジトリのルートで実行してください。

```sh
go version
go run ./cmd/terradb -db :memory:
```

`TerraDB v0.2.0` と表示されたら、`SET message Hello TerraDB`、`GET message`、`EXIT` を順に入力します。`OK` と `Hello TerraDB` が返り、終了することを確認します。`-db :memory:` の場合はデータが残りません。永続化の検証には [Phase 2 の学習資料](docs/learning/phase-02.md)にある一時パスを使います。

## 変更を準備する

1. [ロードマップ](docs/roadmap.md)で対象 Phase の到達目標を確認し、[設計書](docs/architecture.md)と既存のテストを読みます。
2. 期待する振る舞いをテストで表します。正常な入力に加えて、失敗を呼び出し元が検出できることも確認します。
3. 変更を目的に必要な範囲に絞り、既存の挙動を維持します。設計を変えた場合は理由と影響を設計書に残します。
4. 両言語の README、変更履歴、ロードマップ、該当 Phase の日本語学習資料に変更を反映します。今後の予定と実装済みの機能を区別してください。

## 手元で確認する

```sh
gofmt -l .
go vet ./...
go test ./...
go build ./...
go run ./cmd/terradb -db :memory:
```

`gofmt -l .` にファイル名が表示されたら、自分が変更したファイルを `gofmt -w cmd/terradb/main.go` のように指定して整形し、再確認します。テストをキャッシュなしで詳しく見るには `go test -count=1 -v ./...` を実行します。

[GitHub Actions](.github/workflows/ci.yml) は push とプルリクエストを契機に Go 1.26 系で Linux と Windows の検証を行います。CLI は同じ一時ファイルを使って 3 回起動し、更新と削除が再起動後も反映されることを確認します。保存形式を変更する場合は[仕様書](docs/storage-format.md)とテストの固定バイト列を照合し、従来のファイルの扱いを明記します。

## レビューを依頼する

`git status --short` と差分を確認し、秘密情報や生成したデータファイルを含めないでください。プルリクエストには対象 Phase、変更理由、確認手順、実行環境と結果、未確認の項目と理由を書いてください。保存形式に影響する場合は、既存データの扱いと失敗時の復旧方法も説明します。
