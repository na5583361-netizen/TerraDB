# TerraDB

[English](README.md) · [設計書](docs/architecture.md) · [ロードマップ](docs/roadmap.md) · [変更履歴](CHANGELOG.md)

TerraDB は、Go 標準ライブラリだけで文字列の Key-Value DB を一から作り、内部構造を学ぶプロジェクトです。**Phase 6（v0.6.0）** では SQL を字句解析・構文解析して抽象構文木（AST）を表示できます。SQL の実行は Phase 7 の予定です。既存のコマンド、B+ 木、テーブル定義、保存形式を維持しています。

## SQL を実行せずに構造を調べる

Linux または Windows で Go 1.26.0 以上を用意し、リポジトリのルートからメモリ専用モードを起動します。

```sh
go run ./cmd/terradb -db :memory:
```

```text
LEX SeLeCt * FROM 測定;
PARSE SELECT * FROM 測定;
PARSE SELECT 気温, FROM 測定;
PARSE CREATE TABLE 測定 (場所 STRING, 気温 INT, 有効 BOOL);
PARSE INSERT INTO 測定 VALUES ('東京 駅前', -2, TRUE);
PARSE UPDATE 測定 SET 有効 = FALSE WHERE 気温 < 0;
PARSE SELECT 場所 FROM 測定 WHERE 気温 IS NOT NULL ORDER BY 気温 DESC, 場所 LIMIT 10;
PARSE DELETE FROM 測定 WHERE 有効 = FALSE;
PARSE DROP TABLE 測定;
TABLES
COUNT
EXIT
```

`LEX` は入力末尾の `EOF` まで、各トークンの行・桁、種類、元の表記を表示します。`PARSE` は 1 文の AST を 1 行の JSON で返します。最初の 2 回の `PARSE` を比べると、列名の後にカンマを残した場合に、どの位置で解析が止まるか分かります。

```text
{"kind":"SELECT","ast":{"table":"測定","columns":["*"]}}
ERR sql at line 1, column 12: expected identifier, got FROM
```

エラーの後も入力を続けられます。`LEX` と `PARSE` は登録済みの表を参照せず、データや定義も変更しません。最後の `TABLES` は `(empty)`、`COUNT` は `0` です。**SQL を試すときは先頭に `PARSE` を付けてください。** 従来の `DELETE key` は今までどおりキーを削除します。

- 1 行に 1 文を入力し、末尾には任意で `;` を 1 個付けられます。キーワードは ASCII 英字の大小を区別しません。識別子には下記のスキーマの規則を使い、予約語の名前は `"from"` のように囲みます。文字列は単一引用符で囲み、内部の引用符は `''` と重ねます。整数は符号付き 64 ビット十進数、真偽値は `TRUE` と `FALSE` です。
- `WHERE` は列と値を `=`、`!=`、`<>`、`<`、`<=`、`>`、`>=` で比較できます。`IS NULL`、`IS NOT NULL` も使えます。括弧でグループを指定でき、`AND` は `OR` より優先します。
- `SELECT` では `WHERE`、`ORDER BY`、`LIMIT` の順に句を指定できます。並べ替えの方向は列ごとに `ASC`（既定）か `DESC` を指定し、件数は 0 以上の符号なし十進表記で指定します。
- 各リストは 256 項目まで、条件は比較と NULL 判定が合計 256 個、括弧 32 階層までです。`LEX` は最大 20,000 トークンと `EOF` を表示します。
- 表や列の存在確認は行いません。結合、サブクエリ、コメント、`VALUES (NULL)` などの NULL リテラル、複数文は未対応です。[文法と制限](docs/sql-grammar.md)と[日本語の学習資料](docs/learning/phase-06.md)で詳しく説明しています。

## テーブルを定義して行を検証する

新しいメモリ専用セッションで次の順に入力します。

```text
DEFINE 測定 場所:STRING 気温:INT 有効:BOOL
TABLES
DESCRIBE 測定
VALIDATE 測定 "東京 駅前" 22 true
VALIDATE 測定 "東京 駅前" "22" true
COUNT
EXIT
```

`TABLES` は `測定` を、`DESCRIBE` は `場所:STRING`、`気温:INT`、`有効:BOOL` を 1 行ずつ返します。1 回目の検証は `OK`、2 回目は `ERR schema: column "気温" expects INT` です。`VALIDATE` は行を検証するだけで保存しないので、`COUNT` は `0` のままです。定義を残すには `-db readings.db` など未使用のパスを指定し、再起動後に `DESCRIBE 測定` を試してください。

- 表名と列名の先頭は Unicode の文字（Letter）か `_`、2 文字目以降は十進数字や結合記号（Mark）も使えます。大文字と小文字を区別し、Unicode 正規化はしません。名前は UTF-8 で 255 バイトまで、1 DB に最大 256 表、1 表に 1〜256 列です。同じ表名や同じ表内での列名の重複はエラーです。
- 型名は英字の大小を区別しません。`VALIDATE` では列順に全項目を空白区切りで指定します。`STRING` は Go のエスケープが使える二重引用符付きの UTF-8 文字列（`""` も可）、`INT` は符号付き 64 ビット十進整数（`+`・`-` は任意、先頭の 0 も可）、`BOOL` は小文字の `true`・`false` です。暗黙の変換、既定値、NULL はありません。入力を拒否しても定義とキーは変化しません。

## キーの範囲検索とコンパクションを試す

ハードリンクを使えるローカルファイルシステムで、未使用のファイル名を選んでください。

```sh
go run ./cmd/terradb -db sensors.db
```

`TerraDB v0.6.0` と表示されたら、次の順で入力し、範囲検索の結果とコンパクション前後の統計を確認します。

```text
SET sensor:1 23.5 C
SET sensor:1 24.0 C
SET sensor:2 19.0 C
RANGE sensor:1 sensor:2
DELETE sensor:2
STATS
COMPACT
STATS
EXIT
```

範囲検索は `sensor:1 24.0 C` と `sensor:2 19.0 C` を 1 行ずつ返します。削除後に実行する 2 回の `STATS` では、有効なキーはどちらも 1 件です。最初は 4 件のレコードのうち 3 件が不要です。`COMPACT` の実行後には 1 件だけが残り、ファイルが小さくなります。同じ起動コマンドでもう一度開き、上書きと削除が維持されていることを確認しましょう。

```text
GET sensor:1
GET sensor:2
RANGE sensor:1 sensor:2
EXIT
```

応答は順に `24.0 C`、`NOT FOUND`、`sensor:1 24.0 C` です。

| 起動オプション | 保存先 |
| --- | --- |
| 指定なし | 作業ディレクトリの `terradb.db` |
| `-db PATH` | 指定したローカルファイル。存在しなければ新規作成。親ディレクトリは事前に用意 |
| `-db :memory:` | メモリ専用モード。B+ 木に値を直接保持し、終了するとデータは消える |

## コマンド一覧

| コマンド | 応答 |
| --- | --- |
| `SET key value` | 登録または上書き後に `OK` |
| `GET key` | 値、未登録なら `NOT FOUND` |
| `DELETE key` | 削除できたら `OK`、未登録なら `NOT FOUND` |
| `EXISTS key` | `true` または `false` |
| `KEYS` | Go の文字列比較順に 1 行 1 キー、0 件なら `(empty)` |
| `RANGE start end` | 両端を含むキーの昇順で 1 行に 1 組の `key value`、0 件なら `(empty)` |
| `COUNT` | 登録されているキーの数 |
| `STATS` | 有効キー数、総レコード数、ファイルサイズ、不要なレコード数、直近のコンパクション前後のサイズ |
| `COMPACT` | 有効なキーごとに最新のレコード 1 件を残してファイルを作り直し、成功すると `OK` |
| `DEFINE table name:TYPE [name:TYPE ...]` | 新しいテーブルを登録し、成功すると `OK` |
| `TABLES` | Go の文字列比較順に 1 行 1 表、0 件なら `(empty)` |
| `DESCRIBE table` | 定義順に 1 行 1 列の `name:TYPE` |
| `VALIDATE table value [value ...]` | 列数と型が合えば `OK`、不一致なら `ERR`。行は保存しない |
| `LEX sql` | トークンごとに 1 始まりの行と桁、種類、元の表記 |
| `PARSE sql` | SQL 1 文の AST を JSON で表示。エラーなら位置と理由 |
| `HELP` | コマンドの使い方 |
| `EXIT` | セッションを終了。標準入力の終了（EOF）でも終了 |

1 行に 1 コマンドを入力します。コマンド名の大文字・小文字は区別せず、キーは区別します。Key-Value のキーと値には日本語を使えます。キーに空白は使えません。

`SET 挨拶 こんにちは 世界` のように、値に空白を含められます。キーの後の区切り空白は読み飛ばし、値の途中と末尾の空白は保持します。`SET` では引用符もそのまま値に含まれます。値の省略や不正なコマンドには `ERR` で応答し、次の入力を受け付けます。

`RANGE` の条件は `start <= key <= end` です。両端のキーは未登録でも指定できます。`start > end` の場合も該当なしとして `(empty)` を返します。`KEYS` と同じく Go の文字列比較順（バイト列の辞書順）で、大文字・小文字の変換、Unicode 正規化、数値化は行いません。例えば `sensor:1`、`sensor:10`、`sensor:2` の順です。キーと値の間には半角空白を 1 個入れます。1 件ずつ出力するため、途中で読み出しや出力に失敗した場合は、先に表示された行を残してセッションを終了します。

`STATS` のサイズの単位はバイトです。コンパクション前後のサイズは同じセッションで最後に成功したときの記録で、再起動すると両方とも 0 に戻ります。メモリ専用モードでは有効キー数以外がすべて 0 になり、`COMPACT` はエラーを返して次の入力を待ちます。

## ストレージの仕組み

- **読み書き**　[ストレージ](internal/storage/db.go)は変更を追記し、`File.Sync` が成功したら索引を更新して `OK` を返します。削除時は削除記録を追記します。`GET` は索引にある位置からレコードを読み、整合性を検証します。`RANGE` は下限を一度検索してからリーフ間のリンクをたどり、該当する各レコードを同じ手順で検証します。`KEYS` はリンクをたどるだけで、再ソートや値の読み出しは不要です。
- **再起動**　[保存形式 v1](docs/storage-format.md) は Phase 2〜5 と共通です。木はファイルに保存しません。各レコードの CRC32 を検証し、記録順に索引を再構築します。既存の空ファイル、破損、未対応の形式を検出すると、ファイルを変更せずに起動を中止します。
- **コンパクション**　元ファイルを先頭から読み、有効なキーの最新の `SET` だけを同じディレクトリの一時ファイルに書き出します。同期と検証を経て置換し、索引を新しい位置に更新します。

## 制約とデータ保護

- **バックアップ・移動時は 2 ファイルを一緒に扱います。** 初めて `DEFINE` が成功すると本体と同じ場所に `PATH-schema` ができます。DB を閉じてから両方をコピーしてください。定義ファイルがない場合は未登録とみなし、破損時は起動を中止します。`COMPACT` と `STATS` の対象は本体だけです。`-schema` と `-schema-*.tmp` は専用の名前です。
- 同じファイルを同時に開けるのは 1 プロセスです。`-terradb.lock` と `-compact.bak` の接尾辞は TerraDB が使用します。コンパクションには一時ファイルを置く空き容量と、置換中に原本を保持するためのハードリンクが必要です。
- コンパクション中に停止した場合は、退避ファイルを残したまま同じ DB パスで起動してください。[復旧処理](internal/storage/recovery.go)がファイルの状態を検証します。一時ファイルは不完全な可能性があるため、復旧元に使いません。
- ファイルに記録できるキーは最大 64 KiB、値は最大 16 MiB です。[CLI](cmd/terradb/main.go) の入力は改行を含めて 1 行 17 MiB までです。
- 書き込み・同期に失敗するとセッションを終了します。応答がなくても更新が残ることがあります。整合性の検証に失敗した場合は、DB と残っている退避ファイルを保全してください。破損の自動修復や電源断時の完全な復旧には対応していません。

## 開発と学習

[Phase 5 の学習資料](docs/learning/phase-05.md)では、型検証の流れと、定義を保存して再起動する手順を確認できます。[Phase 4 の学習資料](docs/learning/phase-04.md)では B+ 木の分割・削除と性能測定を扱います。

`go test ./...` で SQL 解析、スキーマ、B+ 木、ストレージ、CLI、再起動、異常系を検証できます。[CI](.github/workflows/ci.yml) は Linux と Windows で CLI を複数回起動し、範囲検索、コンパクション、再起動後の定義と型検証、SQL 解析も確認します。

[ロードマップ](docs/roadmap.md)では、Phase 7 で SQL 実行エンジンを実装する予定です。将来は、別プロジェクトのクラウドストレージ TerraDrive でメタデータ管理に使うことも想定しています。

[設計書](docs/architecture.md) · [開発ガイド](CONTRIBUTING.md) · [Phase 6 の引き継ぎ](docs/phase-06-handoff.md)

## ライセンス

[MIT](LICENSE)
