# TerraDB の設計ガイド

設計の本文は [docs/architecture.md](docs/architecture.md) です。変更理由と構成図は本文で管理します。

- [キー一覧のページ取得](docs/architecture.md#キー一覧のページ取得)・[性能比較](docs/performance.md)・[測定の実習](docs/learning/phase-12.md)
- [Web 管理画面とセッション](docs/architecture.md#web-管理画面とセッション)・[JSON API](docs/web-api.md)・[操作手順](docs/web-guide.md)・[2 タブの実習](docs/learning/phase-11.md)
- [TCP とセッション](docs/architecture.md#tcp-とセッション)・[通信仕様](docs/tcp-protocol.md)・[操作手順](docs/tcp-guide.md)
- [先行書き込みと復旧](docs/architecture.md#wal)・[バイナリ形式](docs/wal-format.md)
- [データの流れと役割分担](docs/architecture.md#処理の分担)
- [トランザクション管理](docs/architecture.md#トランザクション管理)・[ACID の保証範囲](docs/architecture.md#acid-の保証範囲)・[在庫移動の実習](docs/learning/phase-08.md)
- [SQL の実行計画と行の操作](docs/architecture.md#sql-の実行計画と行の操作)・[主キー検索と全件走査の実習](docs/learning/phase-07.md)
- [SQL の解析と AST](docs/architecture.md#sql-の解析と-ast)・[文法と制限](docs/sql-grammar.md)・[トークンと木を読む実習](docs/learning/phase-06.md)
- [テーブル定義と行の型検証](docs/architecture.md#テーブル定義と行の型検証)
- [B+ 木の分割・削除と範囲検索の実測例](docs/learning/phase-04.md)
- [コンパクションの手順](docs/architecture.md#コンパクションの手順)
- [保存形式 v1](docs/storage-format.md) と[中断時の復旧](docs/storage-format.md#コンパクション中断時の復旧)
- [実測例とファイルオフセットの図](docs/learning/phase-03.md)
- [SQL 行ファイルと中断時の扱い](docs/storage-format.md#sql-行ファイル)
- [Phase 8 の検証結果と引き継ぎ](docs/phase-08-handoff.md)
- [Phase 7 の検証結果と引き継ぎ](docs/phase-07-handoff.md)
- [Phase 6 の検証結果と引き継ぎ](docs/phase-06-handoff.md)
- [Phase 5 の検証結果と引き継ぎ](docs/phase-05-handoff.md)
- [Phase 4 の検証結果と引き継ぎ](docs/phase-04-handoff.md)
