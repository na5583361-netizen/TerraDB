# Web 管理画面を試す「みどり学習室」

架空の学習室の備品、気温の観測記録、表示テスト用メモ、棚と測定器のキーを 1 つの DB で試せます。必要なのは Go 1.26.0 以上とブラウザーです。

## 1. 練習用 DB を作る

TerraDB のリポジトリのルートで、次のいずれかを実行します。[seed.txt](seed.txt) はローカル CLI 用の UTF-8 テキストです。SQL とキー操作を含むので、Web の SQL エディターには貼り付けません。

**Linux（Bash）**

```sh
mkdir web-trial && go run ./cmd/terradb -db web-trial/demo.db < examples/web-demo/seed.txt
```

**Windows（コマンドプロンプト）**

```bat
mkdir web-trial && go run ./cmd/terradb -db web-trial\demo.db < examples\web-demo\seed.txt
```

`mkdir` に失敗すると登録を開始しません。**実データや作成済みの DB に流し込まないでください。** 最初からやり直すには、作成と起動の両方で `web-trial` を別の新しいディレクトリ名に変えます。既存の DB に重ねると、表の登録に失敗してもキーが書き換わることがあります。

出力に `ERR` がなく、最後の統計で `Active keys: 53`、`Total records: 57`、`Obsolete records: 4` になったら準備完了です。

## 2. 管理画面を開く

両 OS ともリポジトリのルートで実行し、表示された `http://127.0.0.1:…` を同じ端末のブラウザーで開きます。ポートは自動選択です。

```sh
go run ./cmd/terradb -web -web-addr 127.0.0.1:0 -db web-trial/demo.db
```

ダッシュボードの初期値は **3 テーブル、139 行、53 キー** です。以下の SQL は「SQL エディター」で 1 文ずつ実行します。更新確認が出たら対象を確認してください。

### 備品の在庫と 2 タブでの取引

「テーブル」で `inventory` を開きます。28 行が 25 行と 3 行に分かれます。次の SQL で使用中かつ在庫切れの「消しゴム」と「湿度計」を確認できます。

```sql
SELECT id, item FROM inventory WHERE active = TRUE AND stock = 0 ORDER BY id;
```

同じ URL を別タブ B にも開きます。タブ A で次の 3 文を順に実行し、タブ B では最後の SELECT だけを実行します。

```sql
BEGIN;
UPDATE inventory SET stock = 7 WHERE id = 1;
SELECT item, stock FROM inventory WHERE id = 1;
```

方眼ノートの在庫は A で 7、B で 8 です。A で `ROLLBACK;` を実行し、再度 SELECT すると 8 に戻ります。取引を終えてからキーの編集や整理に進んでください。

### 観測記録と表示上限

```sql
SELECT * FROM readings ORDER BY id;
SELECT id, site, measured_at FROM readings WHERE temp_c IS NULL ORDER BY id;
SELECT * FROM readings WHERE id = 105;
```

1 文目は 105 件中先頭 100 件を表示します。「テーブル」なら 5 ページ目で残り 5 行も見られます。2 文目で欠測した ID 13、55、97 が分かります。2 文目と 3 文目をそれぞれ「EXPLAIN」で調べると、先頭が `TableScan` と `PrimaryKeyLookup` に分かれます。

### メモの文字と数値

```sql
SELECT * FROM notes ORDER BY id;
```

SQL の NULL、空文字、文字列の「NULL」を見比べます。4 行目の `<b>標本</b>` はタグを含む文字列のまま表示されます。5・6 行目で絵文字、引用符、符号付き 64 ビット整数の両端を確認できます。

### キーの検索とストレージ整理

- 「Key-Value」の一覧は 25、25、3 件の 3 ページです。`shelf:` の部分検索では 28 件に絞られます。
- 部分検索を残したまま範囲を `shelf:024` から `shelf:028` にすると、両端を含む 5 件です。`shelf:028` の値は「あさがおの種」です。
- `school:hours` は上書き後の `09:00 - 17:00`、削除済みの `school:draft` は未登録です。
- 「ストレージ」で COMPACT を実行すると、総レコード数は 57 → 53、不要レコード数は 4 → 0 になります。キー数と SQL 行数は変わりません。

使い終えたら各タブの「セッションを終了」を選び、端末で Ctrl+C を押します。認証・TLS はありません。外部公開や同じファイルの同時起動は避けてください。

[Web 操作ガイド](../../docs/web-guide.md) · [キー一覧の仕組み](../../docs/learning/phase-12.md) · [復旧手順](../../docs/recovery.md)
