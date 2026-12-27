# Phase 9 からの引き継ぎ

PR #9 の 3ed987a が基点。[教材](learning/phase-09.md)・[形式](wal-format.md)・[復旧](recovery.md)・[ACID](architecture.md#acid-の保証範囲)。

Linux amd64 / Go 1.26.12 で実装前後の `go test -count=1 ./...`、通常テスト、vet、ビルド、race、cover を実施。7 パッケージ成功、storage の文カバレッジ 89.7%。CLI は永続・メモリ起動と別プロセスからの主キー検索を確認。Windows amd64 クロスビルド成功。[実装の CI](https://github.com/na5583361-netizen/TerraDB/actions/runs/52107900993) は Ubuntu と Windows で成功。

`go test -v -count=1 ./internal/storage -run WAL` で再現する。書き込み・同期・置換の失敗は注入。子プロセスは一時ログの部分書き込み、同期前、同期後、公開後、復旧中の行置換前後、Commit 成功後の 7 地点で強制終了。一部の段階はテスト内でファイル状態を組み立てる。電源断・OS 障害・Windows の race は未検証。

レビューではログの削除順序、ロック解放、再適用、空表と制約保持を確認。制約付き表を欠く画像は拒否する。全画像の複製、同期中の待機、異常終了時に残る一時ファイルが課題。WAL 対象外の DDL・KV・COMPACT は従来の復旧手順を使う。

Phase 10 では DB を共有し接続ごとに Session を用意する。切断時に Close で未確定変更を破棄する。応答消失時に自動再送しない。保存エラー時は新規要求を止め、DB を開き直す。
