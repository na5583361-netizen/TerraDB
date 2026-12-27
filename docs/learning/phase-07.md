# Phase 7 学習ノート｜SQL を実行して、行の探し方を比べる

「年齢が 22 の人」と「ID が 2 の人」を検索して、どちらも Alice だけが見つかったとします。TerraDB はそれぞれ何行を調べたのでしょうか。

このノートでは小さな表を作り、`EXPLAIN` で検索方法を確かめます。[Phase 6](phase-06.md) で作った抽象構文木（AST）から、画面に結果の表が出るまでを追ってみましょう。

## 1. 2 行を追加し、1 行を更新して、1 行を削除する

Go 1.26.0 以上でリポジトリのルートから起動します。最後に再起動の実験をするため、ハードリンクを使えるローカルの場所で、未使用のファイル名を選んでください。

```sh
go run ./cmd/terradb -db lesson07.db
```

`TerraDB v0.7.0` と表示されたら、次の SQL を順に入力します。この例のように `CREATE TABLE` の列定義は改行して書けます。以降の文は 1 行に 1 文ずつ入力します。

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

```text
OK
OK 1
OK 1
id | name   | age
---+--------+----
1  | Takuya | 20
2  | Alice  | 22
(2 rows)
name
-----
Alice
(1 row)
OK 1
OK 1
id | name   | age
---+--------+----
1  | Takuya | 21
(1 row)
```

`OK 1` の 1 は対象になった行数です。最後の表では Takuya の年齢が 21 に変わり、Alice の行が消えました。TerraDB では、意図しない一括変更を避けるために `UPDATE` と `DELETE FROM` の実行に `WHERE` が必要です。

- `id` は**主キー**です。同じ表に同じ ID の行を 2 件置くことはできず、`NULL` も入りません。
- `name` は `NOT NULL` なので値が必要です。空文字列 `''` は使えます。
- `age` は未入力でもよい列です。`INTEGER` は符号付き 64 ビット整数の `INT`、`TEXT` は UTF-8 文字列の `STRING` と同じ型です。

同じセッションで Alice を追加し直し、年齢がまだ分からない人も登録します。

```sql
INSERT INTO users VALUES (2, 'Alice', 22);
INSERT INTO users (name, id) VALUES ('海', 3);
SELECT * FROM users;
```

```text
OK 1
OK 1
id | name   | age
---+--------+-----
1  | Takuya | 21
2  | Alice  | 22
3  | 海     | NULL
(3 rows)
```

列名を指定すると、値をその順に渡せます。2 番目の `INSERT` は `name`、`id` の順です。実行時に定義順へ並べ直し、省略した `age` に `NULL` を入れます。列名を省く場合は、定義順に全列の値が必要です。

## 2. どの時点で Alice が選ばれるか

次の 3 行では、同じ問い合わせを構文、実行計画、結果の順に確認できます。

```text
PARSE SELECT name FROM users WHERE age >= 21 ORDER BY age DESC LIMIT 1;
EXPLAIN SELECT name FROM users WHERE age >= 21 ORDER BY age DESC LIMIT 1;
SELECT name FROM users WHERE age >= 21 ORDER BY age DESC LIMIT 1;
```

`PARSE` は構文木を JSON で表示します。続く 2 行の出力を見比べましょう。

```text
plan
----------------
TableScan(users)
Filter
Sort
Limit(1)
Project(name)
(5 rows)
name
-----
Alice
(1 row)
```

**実行計画**は、問い合わせに答えるための処理とその順序を示します。上の `(5 rows)` は計画の 5 ステップを数えたものです。実際の検索結果は 1 行です。

| ステップ | 操作 | この段階に残るデータ |
| --- | --- | --- |
| `TableScan(users)` | 挿入順に全行を調べる | Takuya、Alice、海 |
| `Filter` | `age >= 21` が真になる行を残す | Takuya、Alice |
| `Sort` | `age` の大きい順に並べる | Alice、Takuya |
| `Limit(1)` | 先頭の 1 行を残す | Alice の行 |
| `Project(name)` | 指定された列だけを取り出す。この操作を**射影**と呼ぶ | `Alice` |

ここで先に 1 行に絞ると、最初に条件を満たした Takuya が残ります。先に名前だけを取り出すと、年齢で並べ替えられません。処理の順序が結果を左右します。

## 3. 全件走査と主キー検索の違い

次の 2 文は同じ `Alice` を返す問い合わせの計画です。最初のステップを予想してみてください。

```sql
EXPLAIN SELECT name FROM users WHERE age = 22;
EXPLAIN SELECT name FROM users WHERE id = 2;
```

```mermaid
flowchart TD
    a["age = 22"] --> scan["TableScan(users)"]
    scan --> r1["1 · Takuya · 21"]
    scan --> r2["2 · Alice · 22"]
    scan --> r3["3 · 海 · NULL"]
    r1 --> miss["偽または不明なので除外"]
    r3 --> miss
    r2 --> out["Alice"]
    b["id = 2"] --> lookup["PrimaryKeyLookup(users.id)"]
    lookup --> tree["主キーの B+ 木で 2 を引く"]
    tree --> candidate["位置 1 の行だけを取得"]
    candidate --> check["WHERE の条件全体を確認"]
    check --> out
```

- **全件走査**では、年齢の索引がないため 3 行とも条件を評価します。同じ年齢の人が複数いるかもしれません。
- **主キー検索**では、[B+ 木](phase-04.md) が主キーと行の位置を対応付けます。位置は 0 から始まるので、2 行目の Alice の位置は 1 です。該当する候補は最大 1 行で、キーが見つからなければ条件を評価する行は 0 件です。

行数を n として、各比較にかかる時間を一定とすると、全件走査は O(n)、B+ 木を使った 1 キーの検索は O(log n) です。これは**候補を探す部分**の計算量です。更新や削除では、主キーで対象を特定できても、変更後の表全体を検証して索引を作り直し、永続モードでは SQL の行データ全体を保存します。

### 条件を 1 語だけ変えてみる

```sql
EXPLAIN SELECT name FROM users WHERE id = 2 AND age >= 21;
EXPLAIN SELECT name FROM users WHERE id = 2 OR age >= 21;
```

`AND` では必ず `id = 2` が成り立つので、主キーで候補を探し、その行に対して条件全体を再確認できます。`OR` では `id = 1` の Takuya も年齢の条件を満たします。主キー 2 だけを調べると取りこぼすため、全件走査を選びます。主キーの範囲条件 `id >= 2` も、この版では全件走査です。

```sql
EXPLAIN UPDATE users SET age = 99 WHERE id = 1;
SELECT age FROM users WHERE id = 1;
```

計画には `PrimaryKeyLookup(users.id)`、`Filter`、`Update` と表示されます。続く検索結果は 21 のままです。`EXPLAIN` は `SELECT`、`UPDATE`、`DELETE` の計画を表示するところで止まります。更新後の主キーが別の行と重複するかなど、実際の行に関わる検査は実行時に行います。

## 4. NULL がある行を探す

`NULL` は値がないことを表します。0、空文字列、文字列 `'NULL'` と区別します。CLI では文字列の `'NULL'` を `"NULL"` と表示します。

```sql
SELECT name FROM users WHERE age = NULL;
SELECT name FROM users WHERE age IS NULL;
SELECT name FROM users WHERE age < 21 OR age IS NULL;
SELECT name FROM users ORDER BY age;
```

| 条件・指定 | 結果 | 理由 |
| --- | --- | --- |
| `age = NULL` | 0 行 | 通常の比較で片方でも `NULL` なら、結果は不明。両方が `NULL` でも同じ。 |
| `age IS NULL` | 海 | 値がないことを直接調べる。値がある行には `IS NOT NULL` を使う。 |
| `age < 21 OR age IS NULL` | 海 | 海の行では左が不明、右が真。`OR` 全体は真になる。 |
| `ORDER BY age` | 海、Takuya、Alice | 昇順で `NULL` が先頭、降順で末尾に来る。 |

`WHERE` が残すのは真になる行だけです。`age != NULL` でも比較結果は不明です。TerraDB の論理式では、`AND` は両方が真、`OR` は少なくとも一方が真なら、その行を残せます。一般の論理否定 `NOT (...)` は未対応なので、実装では各条件が真になるかだけを追跡できます。

`ORDER BY` は複数列を指定でき、すべて同じ値なら挿入順を保ちます。文字列はバイト列の辞書順、整数は数値順、真偽値は `FALSE`、`TRUE` の順です。

## 5. エラーが起きた段階を見分ける

```text
PARSE SELECT ag FROM users;
SELECT ag FROM users;
UPDATE users SET age = '21' WHERE id = 1;
UPDATE users SET id = 9 WHERE age >= 21;
SELECT id, name FROM users ORDER BY id;
```

1. `ag` は列名として書けるので、構文解析は成功します。次の行では**意味解析**が登録済みの列を調べ、`ag` がないと分かります。
2. `'21'` は文字列です。整数の `age` に代入しようとすると、行を探す前に型の不一致を検出します。表が空でも同じエラーです。
3. `id = 9` の代入は型が合いますが、変更後に Takuya と Alice の主キーが重なります。変更を加えたコピーを検証してから保存するため、どちらの ID も元のままです。

最後の `SELECT` で、ID が 1、2、3 のままか確かめましょう。入力の誤りは訂正して次の文に進めます。ファイルへの書き込みや同期に失敗した場合はセッションが終了します。その場合、応答を受け取れなかった変更が保存済みの可能性もあります。ファイルを保全し、[復旧手順](../storage-format.md)を確認してください。

## 6. 再起動して同じ行を探す

```text
SET users 読み込み確認
COUNT
COMPACT
EXIT
```

表と同じ名前のキーを登録しました。`COUNT` が返すのは Key-Value のキー数なので 1 です。`COMPACT` は Key-Value 本体の履歴を整理します。もう一度同じパスで開きます。

```sh
go run ./cmd/terradb -db lesson07.db
```

```text
GET users
SELECT name FROM users WHERE id = 2;
DELETE users
SELECT name FROM users WHERE id = 2;
EXIT
```

`GET` は `読み込み確認` を返します。`DELETE users` はキーを削除するため、前後の両方の検索で Alice が見つかります。表の行を削除する構文は `DELETE FROM users WHERE id = 2;` です。

この例では、従来の本体 `lesson07.db` と表定義 `lesson07.db-schema` に加え、行と主キー・NULL の制約を保存する `lesson07.db-rows` が作られます。再起動時には保存された行から主キーの B+ 木を再構築します。SQL の行ファイルは全表で最大 64 MiB、セル数の合計は 1,048,576 個までです。3 列の表に 3 行あれば、`NULL` を含め 9 セルです。

**バックアップは DB を閉じてから、本体と、存在する `-schema`、`-rows` を同じ時点の一組としてコピーします。** `-rows` がない旧版の DB も開けるため、コピーし忘れると行や制約の欠落に気づけない場合があります。

## 7. コードを追いかける

最初の `SELECT name FROM users WHERE age >= 21;` を例に、関数をたどります。

```mermaid
flowchart TD
    input["CLI で入力"] --> parse["sql.Parse で AST を作成"]
    parse -->|PARSE| json["JSON を表示"]
    parse -->|SELECT または EXPLAIN SELECT| exec["executor.Execute"]
    exec --> plan["buildPlan で名前と型を調べ、実行計画を作成"]
    plan -->|EXPLAIN| steps["explain でステップを列挙"]
    plan -->|SELECT| scan["scan で条件を満たす行の位置を取得"]
    scan --> selectRows["selectRows で並べ替え・件数制限・射影"]
    steps --> result["Result に列名と行を格納"]
    selectRows --> result
    result --> display["printTable で表示"]
```

| 読む場所 | 確認する点 |
| --- | --- |
| [CLI](../../cmd/terradb/command.go)・[SQL の入口](../../cmd/terradb/sql.go) | `executeSQL` が [`sql.Parse`](../../internal/sql/parser.go) の結果を実行に渡す。解析だけの `inspectSQL` は DB を受け取らない。 |
| [意味解析](../../internal/executor/bind.go) | `bindTable` が列名を 0 始まりの位置に対応付ける。`bindCondition` が `age` を位置 2 に解決して、各行を検査する関数を作る。 |
| [計画](../../internal/executor/plan.go) | `primaryMatch` が主キーの等号条件を探す。`age >= 21` は該当しないため全件走査になる。 |
| [実行](../../internal/executor/executor.go)・[行と索引](../../internal/storage/rows.go) | `scan` は全件走査に `Rows`、主キー検索に `LookupPrimary` を使う。`selectRows` は残った行から位置 1 の `name` を取り出す。 |
| [結果表示](../../cmd/terradb/table.go) | `printTable` が列名、区切り、値、件数を出力する。 |

[実行テスト](../../internal/executor/executor_test.go)の `TestExplainAndIndexAccess` では、条件を検査する関数が実際に何回呼ばれたかを数えます。続いて [CLI の結合テスト](../../cmd/terradb/execute_test.go)で再起動後の結果を確かめられます。

```sh
go test -count=1 -v ./internal/executor
go test -count=1 -run TestSQLAndKeyCommandsAcrossSessions ./cmd/terradb
```

## 確認問題

1. 3 行の `users` に対して `id = 2 AND age < 21` を指定すると、候補と結果はそれぞれ何行ですか。
2. `id = 1 OR id = 2` では、なぜ主キーを 1 回引くだけでは足りませんか。
3. 年齢のある人だけを年齢の昇順で並べ、最初の 1 人の名前を得るにはどう書きますか。
4. `EXPLAIN UPDATE users SET id = 9 WHERE age >= 21;` が成功したら、更新も成功すると言えますか。

<details>
<summary>答え合わせ</summary>

1. 候補は Alice の 1 行です。年齢が 22 なので、結果は 0 行です。
2. Takuya と Alice の 2 行が条件に合います。この版では `OR` の各枝で別々に索引を引く処理を実装していないので、全件走査します。
3. `SELECT name FROM users WHERE age IS NOT NULL ORDER BY age LIMIT 1;` で Takuya が得られます。`IS NOT NULL` がないと、先頭は海になります。
4. 実行すると 2 行の主キーが重複します。`EXPLAIN` が確認するのは計画を作れるところまでです。

</details>

[対応文法と上限](../sql-grammar.md) · [設計書](../architecture.md) · [ロードマップ](../roadmap.md)
