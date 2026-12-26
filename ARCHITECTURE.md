# TerraDB の設計ガイド

設計の本文は [docs/architecture.md](docs/architecture.md) です。変更理由と構成図は本文で管理します。

- [データの流れと役割分担](docs/architecture.md#処理の分担)
- [テーブル定義と行の型検証](docs/architecture.md#テーブル定義と行の型検証)
- [B+ 木の分割・削除と範囲検索の実測例](docs/learning/phase-04.md)
- [コンパクションの手順](docs/architecture.md#コンパクションの手順)
- [保存形式 v1](docs/storage-format.md) と[中断時の復旧](docs/storage-format.md#コンパクション中断時の復旧)
- [実測例とファイルオフセットの図](docs/learning/phase-03.md)
- [Phase 5 の検証結果と引き継ぎ](docs/phase-05-handoff.md)
- [Phase 4 の検証結果と引き継ぎ](docs/phase-04-handoff.md)
