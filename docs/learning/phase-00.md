# Phase 0 学習ノート｜端末に 1 行が届くまで

> この教材は Phase 0 時点の動作を説明します。[Phase 1](phase-01.md) で入力元、[Phase 2](phase-02.md) でストアが `run` の引数に加わりました。現在のコードでは `go run ./cmd/terradb -db :memory:` で試し、バージョン表示後に `EXIT` を入力してください。

今回の目標は、同じ関数を使って端末に文字を表示し、テストではその文字をメモリ上で調べられる理由を説明することです。まだデータベースへの読み書きは行いません。

## 1. 実行するパッケージを見つける

Go 1.26.0 以上を用意し、リポジトリのルートで次のコマンドを実行します。Linux と Windows のどちらでも同じです。

```sh
go list ./cmd/terradb
go run ./cmd/terradb
```

```text
github.com/na5583361-netizen/TerraDB/cmd/terradb
TerraDB dev
```

1 行目はパッケージのパスです。[go.mod](../../go.mod) の `module` 行と見比べて、どこからがディレクトリ名か確かめてください。モジュールは関連する Go パッケージをまとめる単位です。

2 行目は CLI の出力です。`go run` は指定した `package main` をビルドして実行します。[main.go](../../cmd/terradb/main.go) の `main` 関数から処理を追ってみましょう。

## 2. 出力先を差し替える

`main` は標準出力の `os.Stdout` を `run` に渡します。`run` の引数は `io.Writer` 型です。次の形のメソッドを持つ値なら、どれも出力先として使えます。

```go
Write(p []byte) (n int, err error)
```

`p` は書き込むバイト列、`n` は実際に書けたバイト数、`err` は書き込み時のエラーです。`fmt.Fprintln` は文字列に改行を加え、受け取った出力先の `Write` を呼びます。

| 出力先 | 確かめられること |
| --- | --- |
| `os.Stdout` | 通常の起動で端末に 1 行表示される |
| `*bytes.Buffer` | `TestRun` で、メモリに残った内容が末尾の改行も含めて `"TerraDB dev\n"` と一致する |
| `failingWriter{}` | `TestRunWriteError` で、書き込みに失敗したときの `io.ErrClosedPipe` が `run` の呼び出し元まで届く |

失敗時に標準エラー出力へ報告して終了コード 1 でプロセスを終了するのは `main` の役割です。`run` の中で `os.Exit` を呼ぶと、テストも途中で終了し、返されたエラーを調べることができません。

## 3. 手元で検証する

[テストコード](../../cmd/terradb/main_test.go) を開き、それぞれの `run` に渡している値を確認してから実行します。

```sh
go test -count=1 -v ./cmd/terradb
```

`-count=1` で以前の成功結果を再利用せずに実行し、`-v` で各テストの名前と結果を表示します。失敗を再現するテストでも、期待したエラーを確認できれば `PASS` になります。

GitHub Actions では Linux と Windows の両方で次の項目を確認します。手元では実行した OS での結果が得られます。

| コマンド | 確認すること |
| --- | --- |
| `gofmt -l .` | 整形が必要な Go ファイルがあれば名前を表示する。何も表示されなければ整形済み |
| `go vet ./...` | 書式指定と引数の不一致など、誤りの疑いがある箇所を静的に調べる |
| `go test ./...` | 各パッケージのテストで期待する動作を確認する |
| `go build ./...` | 対象のパッケージをビルドできるか確認する |
| `go run ./cmd/terradb` | CLI が起動して正常に終了するか確認する |

**理解の確認**　`fmt.Fprintln` を `fmt.Fprint` に替えたと仮定すると、どのテストが失敗するでしょうか。

<details>
<summary>答え</summary>

出力内容を比較するテストです。`Fprint` は末尾に改行を追加しないため、最後の 1 バイト（`\n`）が欠けます。端末で見落としやすい違いも、メモリ上で文字列全体を比較すれば検出できます。

</details>
