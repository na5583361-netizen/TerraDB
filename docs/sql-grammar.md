# TerraDB v0.8.0 の SQL 文法

CLI に SQL を直接入力するか、先頭に `SQL` を付けて 1 文ずつ実行します。`DELETE FROM users WHERE id = 1` は表の行を削除します。引数が 1 個の `DELETE key` は従来どおりキーを削除するため、**`DELETE FROM` だけを入力すると `FROM` というキーが削除されます**。

| 入力 | 確認できること |
| --- | --- |
| `LEX SELECT * FROM users;` | トークンの表記、種類、位置 |
| `PARSE SELECT * FROM users;` | 1 文の抽象構文木（AST）を表す JSON |
| `EXPLAIN SELECT * FROM users;` | 登録済みの表や列を照合して作った実行計画。対象の文は実行しない |
| `SELECT * FROM users;` または `SQL SELECT * FROM users;` | 列名、取得した行、件数 |

通常は 1 行に 1 文を入力します。`CREATE TABLE` の実行時は、最初の行を `(` または `,` で終えて、列定義を 1 行ずつ書き、`)` で閉じることもできます。継続行の列名が `GET` などのコマンド名と重なる場合は `"GET"` と引用します。複数行の入力中は、書き込みコマンドも定義の一部として扱います。定義を閉じてから次の操作を入力してください。`LEX` と `PARSE` は 1 行ずつ処理し、表が未登録でも使えます。

## SQL から AST まで

`go run ./cmd/terradb -db :memory:` で起動し、次の 2 行を入力します。

```text
LEX SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;
PARSE SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;
```

[字句解析器](../internal/sql/lexer.go)は、各トークンに種類・元の表記・開始位置を記録します。[構文解析器](../internal/sql/parser.go)は 1 トークンずつ読み、出現位置と前後の規則から各語の役割を決めます。

```mermaid
flowchart TD
    q["SQL 本文"] --> lex["Lexer.Next"]
    lex --> col["SELECT・name"]
    lex --> table["FROM・users"]
    lex --> cond["WHERE・age・>=・18"]
    lex --> sort["ORDER・BY・name"]
    lex --> limit["LIMIT・10"]
    col -->|columns| stmt["Select"]
    table -->|table| stmt
    cond -->|where| stmt
    sort -->|orderBy| stmt
    limit -->|limit| stmt
    stmt --> check{"残りは任意のセミコロンと EOF だけか"}
    check -->|はい| ast["AST を返す"]
    check -->|いいえ| err["エラー位置を返す"]
```

8 桁目と 49 桁目の `name` はどちらも識別子です。前者は取得する列、後者は並べ替える列になります。`>=` は 1 トークンで、`ORDER` と `BY` は別々のトークンです。次の JSON は CLI の 1 行の出力を整形したものです。

```json
{
  "kind": "SELECT",
  "ast": {
    "table": "users",
    "columns": ["name"],
    "where": {
      "column": "age",
      "operator": ">=",
      "value": {"type": "INT", "value": 18}
    },
    "orderBy": [{"column": "name", "direction": "ASC"}],
    "limit": 10
  }
}
```

## 文法規則

二重引用符で囲んだ記号やキーワードは入力中に現れるものです。`[ ]` は省略可能、`{ }` は 0 回以上の繰り返し、`|` は選択、引用符の外の `( )` は規則のグループを表します。`EOF` は入力の終端です。`LEX`、`PARSE`、先頭に付ける `SQL` は CLI のコマンドなので SQL 本文には含めません。

```text
statement   = (create | drop | insert | select | update | delete | explain | transaction) [";"] EOF
transaction = "BEGIN" | "COMMIT" | "ROLLBACK"
explain     = "EXPLAIN" (select | update | delete)
create      = "CREATE" "TABLE" name "(" column {"," column} ")"
column      = name type [primary [notNull] | notNull [primary]]
type        = "STRING" | "TEXT" | "INT" | "INTEGER" | "BOOL" | "BOOLEAN"
primary     = "PRIMARY" "KEY"
notNull     = "NOT" "NULL"
drop        = "DROP" "TABLE" name
insert      = "INSERT" "INTO" name ["(" names ")"] "VALUES" "(" literal {"," literal} ")"
select      = "SELECT" ("*" | names) "FROM" name [where] [orderBy] [limit]
names       = name {"," name}
orderBy     = "ORDER" "BY" orderTerm {"," orderTerm}
orderTerm   = name ["ASC" | "DESC"]
limit       = "LIMIT" digits
update      = "UPDATE" name "SET" assignment {"," assignment} [where]
assignment  = name "=" literal
delete      = "DELETE" "FROM" name [where]
where       = "WHERE" disjunction
disjunction = conjunction {"OR" conjunction}
conjunction = predicate {"AND" predicate}
predicate   = "(" disjunction ")" | name operator literal | name "IS" ["NOT"] "NULL"
operator    = "=" | "!=" | "<>" | "<" | "<=" | ">" | ">="
literal     = string | integer | "TRUE" | "FALSE" | "NULL"
integer     = ["+" | "-"] digits
digits      = digit {digit}
digit       = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
```

### 字句と型

| 対象 | 規則 |
| --- | --- |
| キーワード | ASCII 英字の大小を区別しません。`SeLeCt` の種類は `SELECT` です。上の規則で引用した英単語のうち、次の行に挙げた語を除くものは予約語です。 |
| 文脈で決まる語 | `TEXT`、`INTEGER`、`BOOLEAN`、`PRIMARY`、`KEY`、`EXPLAIN`、`BEGIN`、`COMMIT`、`ROLLBACK` は `LEX` では `identifier` です。構文解析器は、型や制約を指定する位置、または文の先頭で意味を判断します。従来どおり `SELECT key FROM text` や `SELECT begin, commit FROM rollback` も解析できます。 |
| `name` | [Phase 5 の名前](architecture.md#テーブル定義と行の型検証)と同じく、先頭は Unicode の文字（Letter）か `_`、以降は十進数字と結合記号も使えます。大文字・小文字を保ち、正規化しません。予約語と同名の表や列は `"order"` のように囲みます。引用しても空白や引用符は名前に使えません。 |
| `string` | UTF-8 の文字列を単一引用符で囲みます。`''` は空文字列、`'東京 O''Brien'` は `東京 O'Brien` です。内部の空白、大小文字、バックスラッシュはそのまま残ります。 |
| `integer` | 符号と数字の間に空白を入れません。先頭の 0 を許す十進数で、範囲は −9,223,372,036,854,775,808〜9,223,372,036,854,775,807 です。 |
| 真偽値 | `TRUE` と `FALSE` は `BOOL` です。`'TRUE'` は `STRING` です。Phase 5 の `VALIDATE` には従来の表記を使います。 |
| `NULL` | 値がないことを表します。AST では `{"type":"","value":null}` となります。文字列 `'NULL'`、空文字列 `''`、整数 `0`、真偽値 `FALSE` はすべて値がある状態です。 |
| 空白と終端 | 引用符の外の Unicode 空白を読み飛ばします。末尾には任意でセミコロンを 1 個付けられます。セミコロンの後に別の文は置けません。 |

### トランザクションの制御

`BEGIN;` でトランザクションを開始します。同じセッションで複数の文を 1 行ずつ入力し、変更をまとめて確定するには `COMMIT;`、取り消すには `ROLLBACK;` を実行します。いずれも引数は取りません。`BEGIN TRANSACTION;` や、複数の文を並べた `BEGIN; COMMIT;` は入力全体を構文エラーとして拒否します。

`PARSE COMMIT;` の出力は `{"kind":"COMMIT","ast":{}}` です。解析時にはトランザクションの状態を調べず、変更を確定することもありません。実行時には開始済みの状態での `BEGIN`、開始していない状態での `COMMIT` と `ROLLBACK` がエラーになります。既存表の `INSERT`、`UPDATE`、`DELETE FROM` が確定・取り消しの対象です。`CREATE TABLE` と `DROP TABLE` はトランザクションの外で実行します。制約違反や構文エラーの後も、それまでの成功した文の変更は未確定のまま残ります。[トランザクションの実習](learning/phase-08.md)で状態の変化を確認できます。

### 表の定義と書き込み

- `TEXT`、`INTEGER`、`BOOLEAN` は順に `STRING`、`INT`、`BOOL` の別名です。AST と `DESCRIBE` では後者の型名を使います。文字列と整数などの暗黙変換は行いません。
- `CREATE TABLE` の列は既定で `NULL` を許します。`NOT NULL` を付けると値が必須です。`PRIMARY KEY` は 1 表で最大 1 列に指定でき、重複と `NULL` を禁止します。2 つの制約はどちらを先に書いてもよく、AST の `primaryKey` と `notNull` は明示した場合だけ現れます。`DEFINE` で登録した列は従来どおりすべて値が必須です。
- `INSERT` は 1 行ずつ実行します。列リストを省略したら全列の値を定義順に指定します。列リストがあればその順に値を 1 個ずつ指定し、省略した列には `NULL` が入ります。必須列を省略するとエラーです。
- **`UPDATE` と `DELETE` の実行には `WHERE` が必要です。** 文法上は省略できるので `PARSE DELETE FROM users;` は AST を返します。実行時と `EXPLAIN` 時は、意図しない全行の変更を防ぐため、計画を作る段階で拒否します。
- `CREATE TABLE` と `DROP TABLE` の成功時は `OK`、`INSERT`、`UPDATE`、`DELETE` は `OK` と対象行数を返します。`DROP TABLE` は表の定義と全行を削除します。同名の Key-Value のキーは残ります。

### 条件と並べ替え

- `WHERE` は `SELECT`、`UPDATE`、`DELETE` に付けられます。[条件式の解析](../internal/sql/condition.go)では、比較と `IS [NOT] NULL`、`AND`、`OR` の順に優先します。同順位は左結合です。括弧で優先順位を変更できます。
- 同じ型の値を比較します。整数は数値順、文字列は UTF-8 バイト列の辞書順、真偽値は `FALSE`、`TRUE` の順です。
- **比較の片方または両方が `NULL` なら結果は不明（UNKNOWN）です。** `WHERE` は真の行だけを通します。`x = NULL` も `x <> NULL` も単独では 1 行も選びません。値の有無は `x IS NULL` と `x IS NOT NULL` で判定します。AST では `x = NULL` が `Comparison`、`x IS NULL` が `NullTest` です。
- `AND` は両方が真のとき、`OR` は少なくとも片方が真のときに行を通します。例えば `age` が `NULL` なら `age >= 21` は不明ですが、`age >= 21 OR age IS NULL` は真になります。
- `ORDER BY` と `LIMIT` は `SELECT` だけで使えます。`WHERE` → `ORDER BY` → `LIMIT` の順に適用し、出力する列を取り出します。出力にない列でも並べ替えられます。並べ替えは左の列を優先し、`NULL` は `ASC`（既定）では先頭、`DESC` では末尾に置きます。全キーが同順位の場合や `ORDER BY` 省略時には挿入順を保ちます。
- `LIMIT` の件数は符号を付けず、0〜9,223,372,036,854,775,807 の十進数字で指定します。`LIMIT 0` は JSON に `"limit":0` が残り、句を省略した場合は `limit` 自体がありません。

## 解析と実行の例

次のどの行も解析だけを行います。表を登録しなくても試せます。

```text
PARSE CREATE TABLE users (name STRING, age INT, active BOOL);
PARSE INSERT INTO users (name, age, active) VALUES ('東京 O''Brien', 22, TRUE);
PARSE SELECT name FROM users WHERE (age >= 18 OR age IS NULL) AND name IS NOT NULL ORDER BY age DESC, name LIMIT 10;
PARSE UPDATE users SET active = FALSE, age = 20 WHERE name = '東京 O''Brien';
PARSE DELETE FROM users WHERE active != TRUE;
PARSE DROP TABLE users;
PARSE EXPLAIN SELECT * FROM users WHERE id = 1;
```

最後の `PARSE EXPLAIN` は `ast.statement` に対象の `SELECT` の構文木を格納します。次は同じセッションで表を作り、実際の計画を確認します。2 件目の `INSERT` では `age` を省略するため、この列の値は `NULL` になります。

```text
CREATE TABLE users (
    id INTEGER PRIMARY KEY,
    name TEXT NOT NULL,
    age INTEGER
);
INSERT INTO users VALUES (1, 'Takuya', 20);
INSERT INTO users (id, name) VALUES (2, 'Alice');
EXPLAIN SELECT name FROM users WHERE id = 2;
EXPLAIN SELECT name FROM users WHERE age IS NULL;
SELECT name FROM users WHERE age = NULL;
SQL SELECT name FROM users WHERE age IS NULL;
```

最初の `EXPLAIN` では `PrimaryKeyLookup(users.id)`、次の `EXPLAIN` では `TableScan(users)` が先頭に出ます。[実行計画を作る処理](../internal/executor/plan.go)は、主キーと `NULL` 以外の値の等価比較が必須の条件なら B+ 木による検索を選びます。`id = 2 AND age IS NULL` なら、主キーで候補を最大 1 行に絞ってから条件全体を判定できます。`id = 2 OR age IS NULL` は他の行も一致し得るため全件を調べます。

最後の 2 文の結果を比較してください。

```text
name
----
(0 rows)
name
-----
Alice
(1 row)
```

## エラー位置と上限

`SELECT 名, FROM 表` では、カンマの後に列名が必要です。`PARSE` は `ERR sql at line 1, column 11: expected identifier, got FROM` を返します。行と桁は SQL 本文の先頭から 1 始まりで、桁は Unicode コードポイント単位です。タブや結合記号はそれぞれ 1 桁、LF は改行です。Go からは `*sql.Error` の `Pos.Offset` で 0 始まりのバイト位置も取得できます。失敗時には途中の AST を返しません。

| 項目 | 上限 |
| --- | --- |
| Go の `NewLexer` と `Parse` に渡す SQL 本文 | UTF-8 で 17 MiB。超過時は最初の `Next` で拒否 |
| CLI の入力 | コマンド名と改行を含む 1 行全体で 17 MiB。複数行の `CREATE TABLE` は結合後も 17 MiB まで |
| `LEX` の表示 | `EOF` を除いて 20,000 トークン |
| 表名・列名 | それぞれ 255 バイト |
| 列定義・列・値・代入・並べ替えのキー | 各リスト 1〜256 項目 |
| `WHERE` | 括弧 32 階層、比較と NULL 判定を合わせて 256 個 |

構文解析後に、実行エンジンが表や列の存在、重複、列数、型、制約を調べます。`SELECT` の出力列、`ORDER BY` の列、`INSERT` の列、`UPDATE` の代入先は、各リスト内に同じ列を 2 回書けません。空の表や `LIMIT 0` でも参照先や型の誤りを検出します。

## 未対応の構文

1 文で操作できる表は 1 つです。コメント、結合、サブクエリ、集計、別名、実数、算術式、列同士の比較、単独の論理否定 `NOT`、`OFFSET`、複数行をまとめた `INSERT`、複合主キー、表の末尾に書く `PRIMARY KEY (id)`、列の既定値、セーブポイントは未対応です。`EXPLAIN` は `SELECT`、`UPDATE`、`DELETE` だけに使えます。

[解析の学習ノート](learning/phase-06.md) · [実行の学習ノート](learning/phase-07.md) · [設計書](architecture.md#sql-の解析と-ast) · [AST の定義](../internal/sql/ast.go) · [構文テスト](../internal/sql/parser_test.go)
