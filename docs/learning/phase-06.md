# Phase 6 学習ノート｜SQL の文字列から木を作る

```sql
SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;
```

この文には `name` が 2 回出てきます。最初は「取り出す列」、次は「並べ替えに使う列」です。TerraDB が同じ単語から別々の役割を読み取る過程を追ってみましょう。

## 1. SQL をトークンに分ける

Go 1.26.0 以上でリポジトリのルートから起動します。メモリ専用モードなので DB ファイルは作られません。

```sh
go run ./cmd/terradb -db :memory:
```

`TerraDB v0.6.0` と表示されたら、最初の SQL に `LEX` を付けて入力します。

```text
LEX SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;
```

```text
1:1 SELECT "SELECT"
1:8 identifier "name"
1:13 FROM "FROM"
1:18 identifier "users"
1:24 WHERE "WHERE"
1:30 identifier "age"
1:34 >= ">="
1:37 integer "18"
1:40 ORDER "ORDER"
1:46 BY "BY"
1:49 identifier "name"
1:54 LIMIT "LIMIT"
1:60 integer "10"
1:62 ; ";"
1:63 EOF ""
```

文字列を意味のある単位に分ける処理を**字句解析**、分けた単位を**トークン**と呼びます。各行は「行と桁」「種類」「元の表記」の順です。

- 8 桁目と 49 桁目の `name` は、どちらも `identifier`（識別子）です。表名の `users` も同じ種類です。
- `>=` は 1 個の比較演算子です。`ORDER BY` は空白を挟んで `ORDER` と `BY` の 2 個に分かれます。
- `18` と `10` はどちらも整数です。セミコロンの次の `EOF` は入力の終わりを示します。

### 日本語を含む場合の桁の数え方

```text
LEX SeLeCt 気温 FROM 測定 WHERE 気温 >= -2;
```

`SeLeCt` の種類は `SELECT` です。キーワードの英字の大小を揃えても、元の表記は残ります。`-2` は符号を含めて 1 個の整数です。

`LEX` の後の SQL 本文を 1 桁目から数えます。`気温` は UTF-8 で 6 バイトですが、ここでは 2 桁です。`SeLeCt` が 6 桁、空白が 1 桁、`気温` が 2 桁、空白が 1 桁なので、`FROM` は 11 桁目から始まります。Go の `Position.Offset` は 0 始まりのバイト位置で、この `FROM` は 14 です。

## 2. トークンの役割を決めて木を作る

今度は最初の SQL に `PARSE` を付けます。

```text
PARSE SELECT name FROM users WHERE age >= 18 ORDER BY name LIMIT 10;
```

トークンの並びが文法に合うか調べ、各部分の役割を決める処理が**構文解析**です。結果を表す木を**抽象構文木**（Abstract Syntax Tree、AST）と呼びます。

```mermaid
flowchart TD
    input["SQL 本文"] -->|Lexer.Next で 1 個ずつ読む| tokens["SELECT・name・FROM・users・…・EOF"]
    tokens -->|構文解析| s["Select"]
    s -->|columns| c["name"]
    s -->|table| t["users"]
    s -->|where| w["Comparison"]
    w -->|column| n["age"]
    w -->|operator| op[">="]
    w -->|value| v["INT の 18"]
    s -->|orderBy| o["name 昇順"]
    s -->|limit| l["10"]
```

`SELECT` の直後の `name` は列リストに入り、`ORDER BY` の直後の `name` は並べ替えの指定に入ります。`18` は比較する値、`10` は件数の上限です。区切りを示す `FROM` や末尾のセミコロンは木に残りません。

CLI は次の木を 1 行の JSON で返します。ここでは読みやすいように改行しています。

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

並べ替えの方向を省略すると昇順（`ASC`）になります。末尾を `ORDER BY age DESC, name LIMIT 0;` に変えると、`orderBy` に年齢の降順と名前の昇順がこの順で並び、`limit` は `0` になります。`LIMIT` を省略した場合は `limit` 自体が表示されません。

`PARSE` はこの木を作ったところで終了します。`users` を定義していない状態でも成功します。条件の評価、並べ替え、行の取得は Phase 7 の予定です。

## 3. 括弧を移すと、木のどこが変わるか

`where` の一番外側にある `operator` を予想してから、2 文を 1 行ずつ入力してください。

```text
PARSE SELECT 場所 FROM 測定 WHERE 有効 = TRUE OR 気温 < 0 AND 場所 = '東京';
PARSE SELECT 場所 FROM 測定 WHERE (有効 = TRUE OR 気温 < 0) AND 場所 = '東京';
```

```mermaid
flowchart TB
    subgraph one["1 文目"]
        o1["OR"] --> a1["有効 = TRUE"]
        o1 --> b1["AND"]
        b1 --> c1["気温 < 0"]
        b1 --> d1["場所 = '東京'"]
    end
    subgraph two["2 文目"]
        b2["AND"] --> o2["OR"]
        b2 --> d2["場所 = '東京'"]
        o2 --> a2["有効 = TRUE"]
        o2 --> c2["気温 < 0"]
    end
```

`AND` は `OR` より強く結合します。1 文目では「気温が 0 未満かつ場所が東京」が先にひとかたまりになります。2 文目は括弧で左の 2 条件をまとめています。仮に「有効、気温 10 度、大阪」の行を評価すると、1 文目は真、2 文目は偽になります。実際に行を読み、真偽を評価する処理は Phase 7 の予定です。

[condition.go](../../internal/sql/condition.go) では、`disjunction` が `OR` の左右を `conjunction` に読ませ、`conjunction` が `AND` の左右を `predicate` に読ませます。`predicate` が左括弧を見つけると、括弧の内側で再び `disjunction` を呼びます。文法の規則ごとに関数を分け、上から順に読み進める方法を**再帰下降法**と呼びます。

### 値の有無を調べる条件

```text
PARSE SELECT name FROM users WHERE email IS NULL AND name IS NOT NULL;
```

`where` の根は `AND` です。左右の子を見比べましょう。

| 条件 | AST での表現 |
| --- | --- |
| `email IS NULL` | `{"column":"email","operator":"IS NULL"}` |
| `name IS NOT NULL` | `{"column":"name","operator":"IS NOT NULL"}` |

どちらも `NullTest` という種類の節点です。`age >= 18` と違い、右辺に比較する値を持ちません。Phase 6 で `NULL` が使えるのはこの 2 種類の条件です。`email = NULL` や `VALUES (NULL)` はエラーになります。

## 4. エラーを切り分ける

次の入力では、どの段階まで進めるでしょうか。

```text
LEX SELECT FROM 測定
PARSE SELECT FROM 測定
PARSE INSERT INTO 測定 VALUES ('東京, -2, TRUE)
PARSE DELETE FROM 測定; DELETE FROM 測定;
PARSE SELECT * FROM 測定;
```

| 入力 | 確認する点 |
| --- | --- |
| 1 行目 | すべて有効なトークンなので `LEX` は `EOF` まで表示する。 |
| 2 行目 | `SELECT` の直後に列名か `*` が必要。8 桁目の `FROM` で `expected identifier, got FROM` が返る。 |
| 3 行目 | 24 桁目で始まる文字列に閉じ引用符がないため `unterminated string` が返る。 |
| 4 行目 | 17 桁目に 2 文目の `DELETE` がある。1 文目の木も返さない。 |
| 5 行目 | 新しい行で解析をやり直せる。`columns` が `["*"]` の AST が返る。 |

文字列の中に単一引用符を入れるときは `'O''Brien'` のように重ねます。`'東京, 駅前'` のカンマや `'a;b'` のセミコロンも文字列の一部です。空白やカンマだけで入力を切ると、こうした値を壊してしまいます。

## 5. 構文が正しければ登録も成功するか

[Phase 5](phase-05.md) の型検証と比べます。同じセッションで次の順に入力してください。

```text
PARSE CREATE TABLE 測定 (場所 STRING, 気温 INT, 有効 BOOL);
TABLES
DEFINE 測定 場所:STRING 気温:INT 有効:BOOL
PARSE INSERT INTO 測定 VALUES ('東京 駅前', '22', TRUE);
PARSE UPDATE 測定 SET 場所 = '東京 O''Brien 駅前' WHERE 気温 IS NOT NULL;
VALIDATE 測定 "東京 駅前" "22" true
VALIDATE 測定 "東京 駅前" 22 true
SET 測定 記録用のキー
PARSE DELETE FROM 測定;
PARSE DROP TABLE 測定;
GET 測定
DESCRIBE 測定
COUNT
EXIT
```

`PARSE CREATE TABLE` の直後の `TABLES` は `(empty)` です。定義を登録するコマンドは `DEFINE` です。`PARSE INSERT` の 2 番目の値は `{"type":"STRING","value":"22"}` になります。ここでは、列の型との照合は行いません。`PARSE UPDATE` では、重ねた引用符が 1 文字になり、`東京 O'Brien 駅前` の空白や英字の大小も保たれます。

`VALIDATE` では従来の書き方を使います。最初の検証は `ERR schema: column "気温" expects INT`、2 回目は `OK` です。どちらも行を保存しません。

`PARSE DROP TABLE 測定;` は `{"kind":"DROP TABLE","ast":{"table":"測定"}}` を返します。`DELETE FROM` は行の削除、`DROP TABLE` は表の削除を表す構文です。どちらも実行されないので、`GET` は `記録用のキー` を返し、`DESCRIBE` で 3 列を確認でき、`COUNT` は `1` です。**先頭の `PARSE` は大切です。** `DELETE 測定` とだけ入力すると、既存の Key-Value コマンドがキーを削除します。

## 6. ソースとテストを読む順序

| 読む場所 | 追いかける処理 |
| --- | --- |
| [lexer.go](../../internal/sql/lexer.go) | `Next` が文字を読み進め、`quoted` が引用符の終わりを判断する。 |
| [parser.go](../../internal/sql/parser.go) | `Parse` → `statement` → `selectStatement` → `list` とたどり、カンマの後で次の項目を要求する箇所を探す。最後に `EOF` を確認する。 |
| [ast.go](../../internal/sql/ast.go) | `Select` の `Where` に `Comparison`、`NullTest`、`Logical` が入る理由を `Condition` の定義から読む。 |
| [CLI の sql.go](../../cmd/terradb/sql.go) | `inspectSQL` の引数に DB がなく、入力エラーと出力失敗を別々に扱うことを確認する。 |
| [構文テスト](../../internal/sql/parser_test.go)・[CLI テスト](../../cmd/terradb/sql_test.go) | 木全体の比較と、SQL 解析前後で本体とスキーマの全バイトが同じことを確かめる。 |

```sh
go test -count=1 -v ./internal/sql
go test -count=1 -run 'TestLex|TestParse' ./cmd/terradb
```

`WHERE` の括弧の入れ子を 32 階層に制限すると、深すぎる再帰を防げます。一方、括弧のない `OR` の繰り返しでも木は深くなります。そこで比較や `IS NULL` などの条件を合計 256 個までに制限します。SQL 本文は最大 17 MiB、CLI の場合はコマンド名や改行も含む 1 行全体で 17 MiB までです。

`parser.next` はエラーが起きると読み進めるのをやめ、`accept` は一致を返さなくなります。例えば `x = 1 AND` で入力が終わっても、`AND` の右辺を探し続けずにエラーを返せます。

ファズテストでは Go が入力を変化させます。`FuzzLexer` では、読み飛ばす文字が空白だけか、トークンを返すごとに読み取り位置が進むかを調べます。`FuzzParse` では、エラー時に途中の木が返らないか、2 文目の追加を検出できるかを調べます。

```sh
go test -run='^$' -fuzz='^FuzzLexer$' -fuzztime=30s ./internal/sql
go test -run='^$' -fuzz='^FuzzParse$' -fuzztime=30s ./internal/sql
```

## 確認問題

1. `LEX SELECT FROM 測定` が成功しても `PARSE` が失敗するのはなぜですか。
2. `a = 1 AND b = 2 OR c = 3` の木の根は何ですか。`AND` を根にするにはどこを括弧で囲みますか。
3. `VALUES ('-2', -2, FALSE)` の 3 値の型は何ですか。
4. `Parse` が最初のセミコロンで成功を返してしまうと、どんな誤りを見逃しますか。
5. `LIMIT` を省略した場合と `LIMIT 0` の場合を、JSON からどう見分けますか。

<details>
<summary>答え合わせ</summary>

1. 各語は有効なトークンですが、列の位置に `FROM` が現れます。
2. 根は `OR` です。`a = 1 AND (b = 2 OR c = 3)` と書くと根は `AND` です。
3. 順に `STRING`、`INT`、`BOOL` です。引用符を外した後に文字列を数値に変換する処理はありません。
4. 2 文目や末尾の不正な文字を見逃します。余白の後に `EOF` があることまで確認します。
5. 省略時は `limit` 項目がなく、`LIMIT 0` では `"limit":0` が表示されます。

</details>

[対応文法と上限](../sql-grammar.md) · [検証結果](../phase-06-handoff.md) · [ロードマップ](../roadmap.md)
