# Phase 6 学習ノート｜SQL の文字列から木を作る

`SELECT 気温 FROM 測定 WHERE 気温 >= -2;` には、同じ `気温` が 2 回出てきます。最初の `気温` は「取り出したい列」、次の `気温` は「条件に使う列」です。TerraDB がこの違いをどう読み取るか、同じ文を使って追ってみましょう。

## 1. まずトークンを見てみる

Go 1.26.0 以上でリポジトリのルートから起動します。メモリ専用モードなので DB ファイルは作られません。

```sh
go run ./cmd/terradb -db :memory:
```

`TerraDB v0.6.0` と表示されたら、次の 1 行を入力します。最初の単語はわざと大文字と小文字を混ぜています。

```text
LEX SeLeCt 気温 FROM 測定 WHERE 気温 >= -2;
```

```text
1:1 SELECT "SeLeCt"
1:8 identifier "気温"
1:11 FROM "FROM"
1:16 identifier "測定"
1:19 WHERE "WHERE"
1:25 identifier "気温"
1:28 >= ">="
1:31 integer "-2"
1:33 ; ";"
1:34 EOF ""
```

文字列を意味のある単位に分ける処理を**字句解析**、分けた単位を**トークン**と呼びます。各行は「行と桁」「種類」「元の表記」の順です。

- `SeLeCt` の種類は `SELECT` です。キーワードの英字の大小は揃えますが、入力の表記も残します。
- 2 個の `気温` は、どちらも `identifier`（識別子）です。表名の `測定` も同じ種類です。どこで使う名前かは次の段階で分かります。
- `>=` は 1 個の比較演算子、`-2` は符号を含めて 1 個の整数です。`EOF` は入力の終わりを示します。

桁の起点は `LEX` の後の SQL 本文です。`気温` は UTF-8 で 6 バイトですが、ここでは 2 桁です。先頭の `SeLeCt` が 6 桁、空白が 1 桁、`気温` が 2 桁、さらに空白が 1 桁なので、`FROM` は 11 桁目から始まります。Go の `Position.Offset` は 0 始まりのバイト位置で、この `FROM` は 14 です。

## 2. 同じ文の構造を取り出す

続けて次の 1 行を入力します。

```text
PARSE SeLeCt 気温 FROM 測定 WHERE 気温 >= -2;
```

```json
{"kind":"SELECT","ast":{"table":"測定","columns":["気温"],"where":{"column":"気温","operator":">=","value":{"type":"INT","value":-2}}}}
```

トークンの並びが文法に合うか調べ、各部分の役割を決める処理が**構文解析**です。結果を表す木を**抽象構文木**（Abstract Syntax Tree、AST）と呼びます。JSON の各項目を図でたどると次のようになります。

```mermaid
flowchart TD
    s["Select"] --> |columns| c["気温"]
    s --> |table| t["測定"]
    s --> |where| w["Comparison"]
    w --> |column| n["気温"]
    w --> |operator| op[">="]
    w --> |value| v["INT の -2"]
```

`SELECT` の後で列リストを読み、`FROM` の後で表名を読みます。`WHERE` の後の `気温` は比較の左側に入ります。`FROM` という単語自体や末尾のセミコロンは、役割を決めた後の木には残りません。

`PARSE` はこの木を作ったところで終了します。`測定` を定義していない状態でも成功し、検索結果の行は返りません。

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
VALIDATE 測定 "東京 駅前" "22" true
VALIDATE 測定 "東京 駅前" 22 true
SET 測定 記録用のキー
PARSE DELETE FROM 測定;
GET 測定
DESCRIBE 測定
COUNT
EXIT
```

`PARSE CREATE TABLE` の直後の `TABLES` は `(empty)` です。定義を登録するコマンドは `DEFINE` です。`PARSE INSERT` の 2 番目の値は `{"type":"STRING","value":"22"}` になります。ここでは、列の型との照合は行いません。

`VALIDATE` では従来の書き方を使います。最初の検証は `ERR schema: column "気温" expects INT`、2 回目は `OK` です。どちらも行を保存しません。`PARSE DELETE` の後も `GET` は `記録用のキー` を返し、`DESCRIBE` で 3 列を確認でき、`COUNT` は `1` です。**先頭の `PARSE` は大切です。** `DELETE 測定` とだけ入力すると、既存の Key-Value コマンドがキーを削除します。

## 6. ソースとテストを読む順序

| 読む場所 | 追いかける処理 |
| --- | --- |
| [lexer.go](../../internal/sql/lexer.go) | `Next` が文字を読み進め、`quoted` が引用符の終わりを判断する。 |
| [parser.go](../../internal/sql/parser.go) | `Parse` → `statement` → `list` とたどり、カンマの後で次の項目を要求する箇所を探す。最後に `EOF` を確認する。 |
| [ast.go](../../internal/sql/ast.go) | `Select` の `Where` に `Comparison` と `Logical` のどちらも入る理由を `Condition` の定義から読む。 |
| [CLI の sql.go](../../cmd/terradb/sql.go) | `inspectSQL` の引数に DB がなく、入力エラーと出力失敗を別々に扱うことを確認する。 |
| [構文テスト](../../internal/sql/parser_test.go)・[CLI テスト](../../cmd/terradb/sql_test.go) | 木全体の比較と、SQL 解析前後で本体とスキーマの全バイトが同じことを確かめる。 |

```sh
go test -count=1 -v ./internal/sql
go test -count=1 -run 'TestLex|TestParse' ./cmd/terradb
```

## 確認問題

1. `LEX SELECT FROM 測定` が成功しても `PARSE` が失敗するのはなぜですか。
2. `a = 1 AND b = 2 OR c = 3` の木の根は何ですか。`AND` を根にするにはどこを括弧で囲みますか。
3. `VALUES ('-2', -2, FALSE)` の 3 値の型は何ですか。
4. `Parse` が最初のセミコロンで成功を返してしまうと、どんな誤りを見逃しますか。

<details>
<summary>答え合わせ</summary>

1. 各語は有効なトークンですが、列の位置に `FROM` が現れます。
2. 根は `OR` です。`a = 1 AND (b = 2 OR c = 3)` と書くと根は `AND` です。
3. 順に `STRING`、`INT`、`BOOL` です。引用符を外した後に文字列を数値に変換する処理はありません。
4. 2 文目や末尾の不正な文字を見逃します。余白の後に `EOF` があることまで確認します。

</details>

[対応文法と上限](../architecture.md#sql-の解析と-ast) · [検証結果](../phase-06-handoff.md) · [ロードマップ](../roadmap.md)
