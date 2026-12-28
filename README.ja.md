# TerraDB

[English](README.md) · [設計書](docs/architecture.md) · [ロードマップ](docs/roadmap.md) · [変更履歴](CHANGELOG.md)

TerraDB は、Go 標準ライブラリだけでデータベースを一から作り、内部構造を学ぶプロジェクトです。**Phase 12（開発版 v0.12.0）** では日本語 Web 管理画面のキー一覧を改善しました。メモリ上の 1 万件から先頭 25 件を返す処理の割り当ては 1 回 164,984 バイトから 1,144 バイトに減りました。HTTP と応答 JSON の生成は含みません。ブラウザーのタブと TCP 接続ごとに SQL セッションを分け、同じ DB を共有できます。Web API、TCP v1、保存形式は従来どおりです。

[測定結果と再現手順](docs/performance.md) · [公開前チェックリスト](docs/release-checklist.md) · [25 件の取得を追う実習](docs/learning/phase-12.md)

**WAL が残っている DB を旧版で開かないでください。** 先に v0.12 で開いて行を確認し、正常終了します。[復旧手順](docs/recovery.md)・[WAL の実習](docs/learning/phase-09.md)

## ブラウザーで操作する

[検証用サンプル「みどり学習室」](examples/web-demo/README.md)では、備品・観測記録・メモの 139 行と 53 キーをまとめて登録し、ページ送り、2 タブの取引、絞り込み、整理を試せます。

Go 1.26.0 以上でリポジトリのルートから起動します。HTML、CSS、JavaScript は実行ファイルに組み込むため、Node.js、npm、CDN は不要です。

```sh
go run ./cmd/terradb -web -db :memory:
```

同じマシンのブラウザーで表示されたアドレス（既定は `http://127.0.0.1:8088`）を開きます。**SQL エディター** で次の SQL を Ctrl+Enter で **1 文ずつ** 実行します。**テーブル** で `shelf` を選ぶと定義と行が分かります。ダッシュボードで行数を確認できます。**Key-Value** でキーを操作し、**ストレージ** で Key-Value 本体の物理レコードを確認できます。

```sql
CREATE TABLE shelf (id INT PRIMARY KEY, qty INT NOT NULL);
INSERT INTO shelf VALUES (1, 8);
SELECT * FROM shelf;
```

- Ctrl+C で終了します。メモリ上の DB は終了すると消えます。永続化して TCP も使うときは、未使用のパスで `go run ./cmd/terradb -server -web -db sample.db` として **1 プロセスで** 起動し、別の端末から `-client` で接続します。HTTP の空きポートを選ぶには `-web-addr 127.0.0.1:0` を付けます。
- **信頼できる環境でのみ使い、外部へポートを転送しないでください。** どちらもループバック限定で認証・TLS はありません。同じマシンのほかのプログラムからも更新できます。
- SQL 履歴はページのメモリ内に保持します。Web セッションの無操作期限は既定で `-web-ttl 10m` です。期限切れで未確定変更は破棄されます。確定後に応答だけ失われることがあるので、再実行前にデータを確認してください。WAL の対象は永続モードの SQL 行変更だけです。
- JSON 要求は 1 MiB、応答は 4 MiB までです。SQL の結果は先頭 100 行まで表示します。大きな表は「テーブル」でページを切り替えて確認します。

[Web 操作手順](docs/web-guide.md) · [JSON API](docs/web-api.md) · [2 タブで試す教材](docs/learning/phase-11.md)

## TCP で別プロセスから使う

Go 1.26.0 以上で端末を 2 つ開き、リポジトリのルートで操作します。まず端末 1 でサーバーを起動し、待ち受け先の表示を確認します。

```sh
go run ./cmd/terradb -server -db :memory:
```

端末 2 でクライアントを起動し、`SET message こんにちは`、`GET message`、`EXIT` を順に入力します。下のトランザクション例も試せます。サーバーは Ctrl+C で終了します。

```sh
go run ./cmd/terradb -client
```

- 既定は `127.0.0.1:7432` です。両モードともループバック IP に限定しています。認証・暗号化はなく、同じマシンのほかの利用者も更新できるため、信頼できる環境でのみ使ってください。
- 動的ポートを使うにはサーバーに `-addr 127.0.0.1:0` を指定し、表示されたアドレスをクライアントの `-addr` に渡します。永続化する場合はサーバーに `-db PATH` を指定します。起動モードの指定を省くと従来のローカル CLI になります。
- `-client -exec 'COUNT'` で 1 件だけ実行できます。複数行 SQL も 1 引数で送れます。取引は同じ接続で完結させます。パイプ入力はコマンド拒否時に停止し、対話入力では訂正できます。切断時は未確定分を破棄します。
- 同時接続は 64 件、要求は 1 MiB、応答は 4 MiB までです。`-timeout 2m` が既定で、サーバーの受信と送信、クライアントの接続と 1 往復にそれぞれ適用します。**応答が届かなければ再実行前に結果を確認します。** 自動再送はしません。

[操作手順](docs/tcp-guide.md) · [TCP 通信仕様](docs/tcp-protocol.md) · [2 接続で試す教材](docs/learning/phase-10.md)

## トランザクションを試す

Go 1.26.0 以上で、リポジトリのルートからメモリ専用モードを起動します。

```sh
go run ./cmd/terradb -db :memory:
```

```sql
CREATE TABLE stock (id INT PRIMARY KEY, n INT NOT NULL);
INSERT INTO stock VALUES (1, 10);
BEGIN;
UPDATE stock SET n=7 WHERE id=1;
SELECT n FROM stock WHERE id=1;
ROLLBACK;
SELECT n FROM stock WHERE id=1;
BEGIN;
UPDATE stock SET n=8 WHERE id=1;
INSERT INTO stock VALUES (2, 2);
COMMIT;
SELECT * FROM stock ORDER BY id;
```

最初の検索では自分が変更した 7 が見え、`ROLLBACK` すると 10 に戻ります。次のトランザクションでは 2 文をまとめて確定し、最後に `(1, 8)` と `(2, 2)` の 2 行が残ります。再起動後も確認する場合は、起動時に `-db stock.db` のように未使用のパスを指定してください。

- `BEGIN` の外では成功した変更を 1 文ごとに自動コミットします。開始後の `OK 1` は未確定の変更件数です。`EXIT` や EOF でセッションが終了すると未確定の変更を破棄します。
- 構文エラー、制約違反、二重の `BEGIN` では、その文だけを拒否します。以前の変更は残るので、文を直すか `ROLLBACK` してください。続けて `COMMIT` すると成功した文の変更がすべて確定します。
- 既存の複数表を変更できます。トランザクション中はほかのセッションからの書き込みを拒否します。書き手自身も `CREATE TABLE`、`DROP TABLE`、`DEFINE`、`SET`、`DELETE key`、`COMPACT` は使えません。キーの読み取り、`SELECT`、`EXPLAIN` は使えます。
- 同一プロセス内で 1 つの DB を共有する別セッションには、各文が読み取りを始めた時点の確定済みの行が見えます。未確定の行は書き手だけが読めます。従来のファイルロックにより、別の CLI から同じファイルを同時には開けません。
- 確定時の保存エラーでトランザクションは終了し、以降の書き込みを停止します。置換後の同期や応答出力に失敗した可能性があるため、**再実行前に開き直して行を確認してください。** SQL 行変更は確定時に WAL を先に同期し、起動時に復旧します。[ACID の保証範囲](docs/architecture.md#acid-の保証範囲)を参照してください。

## SQL で行を操作し、再起動後に検索する

Linux または Windows で Go 1.26.0 以上を用意し、リポジトリのルートから起動します。例を試すときは未使用のファイル名を選んでください。

```sh
go run ./cmd/terradb -db users.db
```

`TerraDB v0.12.0` と表示されたら、次の順に入力します。

```sql
CREATE TABLE users (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    age INTEGER
);

INSERT INTO users VALUES (1, 'Takuya', 20);
INSERT INTO users VALUES (2, 'Alice', 22);

SELECT * FROM users;
SELECT name FROM users WHERE age >= 21;

UPDATE users SET age = 21 WHERE id = 1;

DELETE FROM users WHERE id = 2;

SELECT * FROM users;
```

最初の検索では 2 人とも表示され、21 歳以上に絞ると Alice だけが表示されます。更新と削除はそれぞれ `OK 1` を返します。最後の検索結果は次の 1 行です。

```text
id | name   | age
---+--------+----
1  | Takuya | 21
(1 row)
```

`EXIT` で終了し、同じ起動コマンドでもう一度開きます。今度は検索方法を確認してから、主キーで 1 行を取り出します。

```text
EXPLAIN SELECT name FROM users WHERE age >= 21 ORDER BY name LIMIT 10;
EXPLAIN SELECT * FROM users WHERE id = 1;
SELECT * FROM users WHERE id = 1;
EXIT
```

最初の実行計画は `TableScan(users)` で始まります。全行を調べ、条件を満たした行を並べ替えてから件数を制限する計画です。次は `PrimaryKeyLookup(users.id)` で始まります。主キーの B+ 木で候補を探して条件を確認します。最後の `SELECT` を実行すると、再起動後も Takuya の年齢は 21 です。

## SQL の使い方

- 1 行に 1 文を入力し、末尾には任意で `;` を 1 個付けられます。`CREATE TABLE` を複数行で書く場合は、例のように最初の行を `(` または `,` で終え、各列の名前と型を同じ行に書きます。CLI のコマンドと同じ列名は `"get"` のように囲んでください。
- キーワードは ASCII 英字の大小を区別しません。識別子には下記のスキーマの規則を使い、予約語の名前は `"from"` のように囲みます。文字列は単一引用符で囲み、内部の引用符は `'King''s Cross'` のように重ねます。
- `CREATE TABLE` の型は `INTEGER`（`INT`）、`TEXT`（`STRING`）、`BOOLEAN`（`BOOL`）です。整数は符号付き 64 ビット十進数、真偽値は `TRUE` と `FALSE` です。1 列を `PRIMARY KEY` に指定でき、重複と `NULL` は禁止されます。他の列は `NOT NULL` を付けなければ `NULL` を許します。
- `INSERT` は 1 行ずつ、全列を定義順に指定するか、列を明示して値を渡します。列を明示したときの省略列は `NULL` になります。必須の値がない場合、主キーの重複や型の不一致がある場合は、表を変更せずにエラーを返します。
- `WHERE` は列と値を `=`、`!=`、`<>`、`<`、`<=`、`>`、`>=` で比較します。どちらかが `NULL` なら `age = NULL` も含めて結果は不明（UNKNOWN）です。`NULL` の判定には `IS NULL` または `IS NOT NULL` を使います。条件が真の行だけが対象です。`AND` は `OR` より優先し、括弧で順序を変えられます。
- `SELECT` では `WHERE`、`ORDER BY`、`LIMIT` の順に句を指定できます。複数の並べ替え列ごとに `ASC`（既定）か `DESC` を指定します。昇順では `NULL` が先頭、文字列はバイト列の辞書順、真偽値は `FALSE`、`TRUE` の順です。同順位では挿入順を保ちます。`LIMIT 0` では見出し、区切り線と件数だけを表示します。
- **`UPDATE` と `DELETE FROM` には `WHERE` が必要です。** `DELETE key` は従来どおりキーを削除します。`DELETE FROM` の 2 語だけなら `FROM` というキーが対象です。先頭に `SQL` を付けると必ず SQL として解釈します。`DROP TABLE` は表の定義と全行を削除します。同名のキーには影響しません。
- 結合、サブクエリ、集計、算術式、コメント、1 コマンド内の複数文、セーブポイントは未対応です。[文法と制限](docs/sql-grammar.md)と[学習資料](docs/learning/phase-07.md)も参照してください。

## SQL を実行せずに構造を調べる

別のセッションをメモリ専用モードで起動します。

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

エラーの後も入力を続けられます。最後の `TABLES` は `(empty)`、`COUNT` は `0` です。`LEX` と `PARSE` は登録済みの表を参照しないため、未登録の表でも抽象構文木（AST）を確認できます。`EXPLAIN` は登録済みの定義と名前・型を照合し、文を実行せずに計画を表示します。

各リストは 256 項目まで、条件は比較と NULL 判定が合計 256 個、括弧 32 階層までです。`LEX` は最大 20,000 トークンと `EOF` を表示します。[構文解析の学習資料](docs/learning/phase-06.md)で詳しく説明しています。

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
- 型名は英字の大小を区別しません。`VALIDATE` では列順に全項目を空白区切りで指定します。`STRING` は Go のエスケープが使える二重引用符付きの UTF-8 文字列（`""` も可）、`INT` は符号付き 64 ビット十進整数（`+`・`-` は任意、先頭の 0 も可）、`BOOL` は小文字の `true`・`false` です。`DEFINE` で作成した列はすべて `NULL` 禁止です。`VALIDATE` は `NULL` の入力や暗黙の型変換に対応していません。`DEFINE` で作成した表も SQL から操作できます。

## キーの範囲検索とコンパクションを試す

ハードリンクを使えるローカルファイルシステムで、未使用のファイル名を選んでください。

```sh
go run ./cmd/terradb -db sensors.db
```

`TerraDB v0.12.0` と表示されたら、次の順で入力し、範囲検索の結果とコンパクション前後の統計を確認します。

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
| `DESCRIBE table` | 定義順に 1 行 1 列の `name:TYPE`。主キーには `PRIMARY KEY`、NULL を許す列には `NULL` が付く |
| `VALIDATE table value [value ...]` | 列数と型が合えば `OK`、不一致なら `ERR`。行は保存しない |
| `LEX sql` | トークンごとに 1 始まりの行と桁、種類、元の表記 |
| `PARSE sql` | SQL 1 文の AST を JSON で表示。エラーなら位置と理由 |
| `BEGIN` | 書き込み権を取得して行のトランザクションを開始 |
| `COMMIT` | 未確定の行変更をまとめて公開し、成功時に `OK` |
| `ROLLBACK` | 未確定の変更をすべて破棄し、書き込み権を解放 |
| `CREATE TABLE`、`DROP TABLE` | 表の作成・削除に成功すると `OK` |
| `INSERT`、`UPDATE`、`DELETE FROM` | `OK` と、追加した行数または条件に一致した行数 |
| `SELECT` | 列名、結果の行、件数。文字列の `"NULL"` や `""` は引用符を付けて `NULL` と区別 |
| `EXPLAIN sql` | `SELECT`、`UPDATE`、`DELETE` の実行計画 |
| `HELP` | コマンドの使い方 |
| `EXIT` | セッションを終了。標準入力の終了（EOF）でも終了 |

CLI での Key-Value の操作は 1 行に 1 コマンドを入力します。コマンド名の大文字・小文字は区別せず、キーは区別します。Key-Value のキーと値には日本語を使えます。キーに空白は使えません。

`SET 挨拶 こんにちは 世界` のように、値に空白を含められます。キーの後の区切り空白は読み飛ばし、値の途中と末尾の空白は保持します。`SET` では引用符もそのまま値に含まれます。値の省略や不正なコマンドには `ERR` で応答し、次の入力を受け付けます。

`RANGE` の条件は `start <= key <= end` です。両端のキーは未登録でも指定できます。`start > end` の場合も該当なしとして `(empty)` を返します。`KEYS` と同じく Go の文字列比較順（バイト列の辞書順）で、大文字・小文字の変換、Unicode 正規化、数値化は行いません。例えば `sensor:1`、`sensor:10`、`sensor:2` の順です。キーと値の間には半角空白を 1 個入れます。ローカル CLI では 1 件ずつ出力するため、途中で読み出しや出力に失敗した場合は、先に表示された行を残してセッションを終了します。

`STATS` のサイズの単位はバイトです。コンパクション前後のサイズは DB を開いてから最後に成功したときの記録で、再起動すると両方とも 0 に戻ります。メモリ専用モードでは有効キー数以外がすべて 0 になり、`COMPACT` はエラーを返して次の入力を待ちます。

## ストレージの仕組み

- **Key-Value の読み書き**　[ストレージ](internal/storage/db.go)は変更を追記し、`File.Sync` が成功したら索引を更新して `OK` を返します。削除時は削除記録を追記します。`GET` は索引にある位置からレコードを読み、整合性を検証します。`RANGE` は下限を一度検索してからリーフ間のリンクをたどり、該当する各レコードを同じ手順で検証します。`KEYS` はリンクをたどるだけで、再ソートや値の読み出しは不要です。Web のキー一覧では表示分だけをコピーします。部分一致では総数を求めるため指定範囲を走査します。
- **再起動**　[保存形式 v1](docs/storage-format.md) は Phase 2〜7 と共通です。木はファイルに保存しません。各レコードの CRC32 を検証し、記録順に索引を再構築します。既存の空ファイル、破損、未対応の形式を検出すると、ファイルを変更せずに起動を中止します。
- **コンパクション**　元ファイルを先頭から読み、有効なキーの最新の `SET` だけを同じディレクトリの一時ファイルに書き出します。同期と検証を経て置換し、索引を新しい位置に更新します。
- **SQL の行**　`PATH-schema` は Phase 5 の形式で名前と型を保存します。必要に応じて `PATH-rows` に行、主キーの指定、NULL の可否を記録します。行の変更を確定するときにこのファイル全体を 1 回保存し、対象の表がなくなれば削除します。起動時に CRC32 と定義を検証し、主キー索引を再構築します。`KEYS`、`RANGE`、`COUNT`、`STATS`、`COMPACT` は Key-Value だけを対象にします。

## 制約とデータ保護

- **DB を閉じ、`PATH`、`PATH-schema`、`PATH-rows`、`PATH-terradb.wal` のうち存在するファイルすべてを一緒にバックアップ・移動してください。** `PATH-rows` が失われても、SQL の行がない旧 DB と区別できません。v0.7.0 より前の版からは SQL の行や追加の制約を確認できません。`-schema`、`-rows` とそれぞれの `-*.tmp` は専用の名前です。
- SQL の行はすべてメモリに保持します。どちらのモードでも、1 DB あたり合計 1,048,576 セル、`PATH-rows` 形式に変換したサイズで 64 MiB が上限です。大量の行を検索・更新するときには追加のメモリが必要です。
- 同じファイルを同時に開けるのは 1 プロセスです。`-terradb.lock` と `-compact.bak` の接尾辞は TerraDB が使用します。コンパクションには一時ファイルを置く空き容量と、置換中に原本を保持するためのハードリンクが必要です。
- コンパクション中に停止した場合は、退避ファイルを残したまま同じ DB パスで起動してください。[復旧処理](internal/storage/recovery.go)がファイルの状態を検証します。一時ファイルは不完全な可能性があるため、復旧元に使いません。
- ファイルに記録できるキーは最大 64 KiB、値は最大 16 MiB です。[CLI](cmd/terradb/main.go) の入力は改行を含めて 1 行 17 MiB までです。複数行の `CREATE TABLE` は連結した文にも 17 MiB の上限があります。
- 書き込み・同期に失敗するとセッションを終了します。応答がなくても更新が残ることがあります。整合性の検証に失敗した場合は、DB と残っている退避ファイルを保全してください。破損の自動修復や電源断時の完全な復旧には対応していません。

## 開発と学習

[Phase 8 の学習資料](docs/learning/phase-08.md)では、2 行の在庫移動を例に排他制御と ACID の範囲を確認します。[Phase 7 の学習資料](docs/learning/phase-07.md)では SQL の入力から実行計画の作成、主キー検索、結果の表示までをたどります。[Phase 5 の学習資料](docs/learning/phase-05.md)では、型検証の流れと、定義を保存して再起動する手順を確認できます。[Phase 4 の学習資料](docs/learning/phase-04.md)では B+ 木の分割・削除と性能測定を扱います。

`go test ./...` で SQL の解析と実行、スキーマ、B+ 木、ストレージ、CLI、TCP、HTTP、再起動、異常系を検証できます。[CI](.github/workflows/ci.yml) は Linux と Windows で CLI を複数回起動し、範囲検索、コンパクション、再起動後の定義と型検証、SQL の実行、確定・取り消し・未確定終了後の復元を確認します。Linux では `go test -race -count=1 ./...` も実行します。

今後の予定は[ロードマップ](docs/roadmap.md)を参照してください。将来は、別プロジェクトのクラウドストレージ TerraDrive でメタデータ管理に使うことも想定しています。

[設計書](docs/architecture.md) · [開発ガイド](CONTRIBUTING.md) · [Phase 12 の引き継ぎ](docs/phase-12-handoff.md)

## ライセンス

[MIT](LICENSE)
