# TerraDB v0.6.0 の SQL 文法

Phase 6 で扱う SQL は次の 6 種類です。CLI は `LEX` でトークンを表示し、`PARSE` で 1 文を抽象構文木（AST）に変換します。名前解決、行の取得や更新、表の作成や削除は行いません。既存のキーを削除する `DELETE key` とは区別してください。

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

二重引用符で囲んだ記号やキーワードは入力中に現れるものです。`[ ]` は省略可能、`{ }` は 0 回以上の繰り返し、`|` は選択、引用符の外の `( )` は規則のグループを表します。`EOF` は入力の終端です。`LEX` と `PARSE` は CLI のコマンドなので SQL 本文には含めません。

```text
statement   = (create | drop | insert | select | update | delete) [";"] EOF
create      = "CREATE" "TABLE" name "(" column {"," column} ")"
column      = name ("STRING" | "INT" | "BOOL")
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
literal     = string | integer | "TRUE" | "FALSE"
integer     = ["+" | "-"] digits
digits      = digit {digit}
digit       = "0" | "1" | "2" | "3" | "4" | "5" | "6" | "7" | "8" | "9"
```

### 字句と型

| 対象 | 規則 |
| --- | --- |
| キーワード | 上の規則にある英単語は予約語です。ASCII 英字の大小を区別しません。`SeLeCt` の種類は `SELECT` です。 |
| `name` | [Phase 5 の名前](architecture.md#テーブル定義と行の型検証)と同じく、先頭は Unicode の文字（Letter）か `_`、以降は十進数字と結合記号も使えます。大文字・小文字を保ち、正規化しません。予約語と同名の表や列は `"order"` のように囲みます。引用しても空白や引用符は名前に使えません。 |
| `string` | UTF-8 の文字列を単一引用符で囲みます。`''` は空文字列、`'東京 O''Brien'` は `東京 O'Brien` です。内部の空白、大小文字、バックスラッシュはそのまま残ります。 |
| `integer` | 符号と数字の間に空白を入れません。先頭の 0 を許す十進数で、範囲は −9,223,372,036,854,775,808〜9,223,372,036,854,775,807 です。 |
| 真偽値 | `TRUE` と `FALSE` は `BOOL` です。`'TRUE'` は `STRING` です。Phase 5 の `VALIDATE` には従来の表記を使います。 |
| 空白と終端 | 引用符の外の Unicode 空白を読み飛ばします。末尾には任意でセミコロンを 1 個付けられます。セミコロンの後に別の文は置けません。 |

### 条件と並べ替え

- `WHERE` は `SELECT`、`UPDATE`、`DELETE` に付けられます。[条件式の解析](../internal/sql/condition.go)では、比較と `IS [NOT] NULL`、`AND`、`OR` の順に優先します。同順位は左結合です。括弧で優先順位を変更できます。
- `x IS NULL` と `x IS NOT NULL` は値を持たない `NullTest` です。`NULL` はこの構文でのみ使えます。`x = NULL` や `VALUES (NULL)` は受け付けません。既存の列型や保存形式への変更はありません。
- `ORDER BY` と `LIMIT` は `SELECT` だけで使えます。`WHERE` → `ORDER BY` → `LIMIT` の順に、それぞれ独立して省略できます。並べ替えのキーは指定順に保持し、各列の方向は省略すると `ASC` です。
- `LIMIT` の件数は符号を付けず、0〜9,223,372,036,854,775,807 の十進数字で指定します。`LIMIT 0` は JSON に `"limit":0` が残り、句を省略した場合は `limit` 自体がありません。

## 6 種類の入力例

次のどの行も解析だけを行います。表を登録しなくても試せます。

```text
PARSE CREATE TABLE users (name STRING, age INT, active BOOL);
PARSE INSERT INTO users (name, age, active) VALUES ('東京 O''Brien', 22, TRUE);
PARSE SELECT name FROM users WHERE (age >= 18 OR age IS NULL) AND name IS NOT NULL ORDER BY age DESC, name LIMIT 10;
PARSE UPDATE users SET active = FALSE, age = 20 WHERE name = '東京 O''Brien';
PARSE DELETE FROM users WHERE active != TRUE;
PARSE DROP TABLE users;
```

## エラー位置と上限

`SELECT 名, FROM 表` では、カンマの後に列名が必要です。`PARSE` は `ERR sql at line 1, column 11: expected identifier, got FROM` を返します。行と桁は SQL 本文の先頭から 1 始まりで、桁は Unicode コードポイント単位です。タブや結合記号はそれぞれ 1 桁、LF は改行です。Go からは `*sql.Error` の `Pos.Offset` で 0 始まりのバイト位置も取得できます。失敗時には途中の AST を返しません。

| 項目 | 上限 |
| --- | --- |
| Go の `NewLexer` と `Parse` に渡す SQL 本文 | UTF-8 で 17 MiB。超過時は最初の `Next` で拒否 |
| CLI の入力 | コマンド名と改行を含む 1 行全体で 17 MiB |
| `LEX` の表示 | `EOF` を除いて 20,000 トークン |
| 表名・列名 | それぞれ 255 バイト |
| 列定義・列・値・代入・並べ替えのキー | 各リスト 1〜256 項目 |
| `WHERE` | 括弧 32 階層、比較と NULL 判定を合わせて 256 個 |

1 文につき 1 表を対象とし、`INSERT` は 1 行分です。コメント、結合、サブクエリ、実数、算術式、列同士の比較、`OFFSET` は未対応です。表や列の存在、名前の重複、列数や型の一致は構文解析では検証しません。SQL によるデータ操作は Phase 7 の予定です。

[学習ノート](learning/phase-06.md) · [設計書](architecture.md#sql-の解析と-ast) · [AST の定義](../internal/sql/ast.go) · [構文テスト](../internal/sql/parser_test.go)
