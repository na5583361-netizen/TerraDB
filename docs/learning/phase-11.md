# Phase 11　ブラウザーの 2 つのタブで在庫を読む

[Phase 10](phase-10.md) の本棚を、今度は Web 管理画面で操作します。棚 1 に 8 冊、棚 2 に 2 冊あります。3 冊を移す途中で、別のタブには何冊見えるでしょうか。まず結果を予想してから、ブラウザーが送る要求と DB 内の変更を対応させてみましょう。

## 1. ブラウザーとサーバーをつなぐ

Go 1.26.0 以上で、リポジトリのルートから実行します。今回のデータはメモリ上にだけ置きます。サーバーを止めると消えるので、何度でも最初から試せます。

```sh
go run ./cmd/terradb -web -server -db :memory: -timeout 10m
```

端末に表示された Web のアドレス（既定は `http://127.0.0.1:8088`）を新しいタブ A と B でそれぞれ開きます。TCP クライアントも使うため `-server` を指定しました。Web だけなら省略できます。両方のポートを自動で選ぶには `-web-addr 127.0.0.1:0 -addr 127.0.0.1:0` を追加します。

```mermaid
flowchart LR
    A["タブ A"] <-->|HTTP と JSON| H
    B["タブ B"] <-->|HTTP と JSON| H
    C["CLI クライアント"] <-->|TCP プロトコル v1| T
    subgraph process["TerraDB サーバー（1 プロセス）"]
        H["net/http"] -->|トークン A| SA["Session A"]
        H -->|トークン B| SB["Session B"]
        T["TCP 接続"] --> SC["Session C"]
        SA --> DB[("共有の storage.DB")]
        SB --> DB
        SC --> DB
    end
```

**TCP** は相手との間でバイト列を順番に運びます。どこまでが一つの命令かは、上位のプロトコルで決めます。Phase 10 の CLI では長さと種別を持つ独自のフレームを使います。今回のブラウザーも TCP を使い、その上で **HTTP** という規則に従って要求と応答をやり取りします。送る内容と読み方が異なるので、ブラウザーには TCP クライアント用のポート（既定の 7432）を指定しません。

HTTP ではブラウザーが先に要求を送ります。例えば `GET /` なら、`GET` が取得を表すメソッド、`/` が取得先のパスです。サーバーは処理結果を示すステータスコード（成功なら通常 200）、本文の種類などを示すヘッダー、ページ本体を返します。ブラウザーは HTML を読んで、追加のファイルを取得します。

| ファイル | 役割 |
| --- | --- |
| [index.html](../../internal/web/static/index.html) | HTML が見出しや入力欄、ボタンなど画面の構造を決めます。 |
| [style.css](../../internal/web/static/style.css) | CSS が配色、画面幅に合わせた配置やキーボード操作時のフォーカス表示を決めます。 |
| [app.js](../../internal/web/static/app.js) | JavaScript がボタン操作を受け取り、サーバーに問い合わせ、結果を画面に反映します。 |

Go の `//go:embed` はコンパイル時にこれらのファイルを実行ファイルに収めます。配信時に作業ディレクトリを公開する必要がありません。ソースを変更したら再ビルドし、サーバーを起動し直します。

## 2. 画面の表と JSON を見比べる

A の「SQL エディター」で以下を **1 文ずつ** 実行します。1 文を複数行に分けても構いません。実行ボタンか Ctrl+Enter を使います。

```sql
CREATE TABLE shelf (id INT PRIMARY KEY, qty INT NOT NULL, note TEXT);
INSERT INTO shelf VALUES (1, 8, NULL);
INSERT INTO shelf VALUES (2, 2, 'NULL');
```

「テーブル」で `shelf` を選びます。`id` が主キー、`qty` が必須、`note` が NULL を許す列です。2 行あることを確認したら、ブラウザーの開発者ツールで「ネットワーク」を開き、「SQL エディター」で次の文を実行します。

```sql
SELECT id, qty, note FROM shelf ORDER BY id;
```

`/api/sql` 宛ての要求と応答を探します。**API** はプログラム同士がデータを受け渡すための取り決めです。**REST** は、表などの対象を URL で識別し、HTTP のメソッドを取得や更新の意味に合わせて使う設計の考え方です。TerraDB は取引の状態をサーバーに持ち、操作名ごとに `POST` を受け付けます。読み取りでも SQL 本文や改行を含むキーを URL に残さず、要求の本文に入れます。

`Content-Type: application/json` は、本文が **JSON** という共通のデータ形式であることを示します。中かっこは名前と値の組、角かっこは順序のある配列です。要求本文の例です。

```json
{"sql":"SELECT id, qty, note FROM shelf ORDER BY id;"}
```

応答の `data` 部分を抜き出すと、列名と同じ順に値が並びます。

```json
{
  "kind": "SELECT",
  "columns": ["id", "qty", "note"],
  "rows": [
    [{"int":"1"}, {"int":"8"}, null],
    [{"int":"2"}, {"int":"2"}, "NULL"]
  ],
  "total": 2,
  "affected": 0
}
```

- 1 行目の `null` は値がないこと、2 行目の `"NULL"` は 4 文字の文字列を表します。空文字列 `""` とも区別できます。
- 整数を `{"int":"8"}` の形で送る理由は、JavaScript の `Number` では Go の 64 ビット整数をすべて正確には表せないためです。例えば `9007199254740993` を十進文字列のまま受け取ると、末尾までそのまま表示できます。`int` という印があるので文字列の列とも区別できます。
- `total` は検索結果の件数、`affected` は行変更の対象件数です。Web で一度に返す行は最大 100 件です。表全体は「テーブル」でページを切り替えて読みます。

**Fetch API** の `fetch` を呼ぶと、応答を待つ処理を表す `Promise` がすぐに返ります。`await` を使うと、その非同期関数の続きは応答が届いてから実行されます。待ち時間にもブラウザーは画面を描き直せます。実行中にもう一度ボタンが押される可能性があるので、二重実行を防ぐ必要があります。

次に `EXPLAIN SELECT qty FROM shelf WHERE id=1;` を実行します。最初の行の `PrimaryKeyLookup(shelf.id)` は、主キーの B+ 木を使って候補を絞る計画です。続いて `Filter` で条件を確認し、`Project(qty)` で表示列を選びます。`EXPLAIN` では計画の作成までを行います。

## 3. タブをまたぐ取引を観察する

HTTP の個々の要求は独立しています。同じタブからでも複数の接続を使うことがあり、複数タブの要求が同じ接続を通ることもあります。TerraDB は新しいページを開くと `POST /api/session` でランダムなトークンを発行し、ページ内のメモリに保持します。各要求に `X-Terra-Session` ヘッダーとして付けると、サーバーは対応する `executor.Session` を見つけられます。**トークンの値を共有したり、画面写真に写したりしないでください。**

1. A の上部にある「自動コミット」から `BEGIN` を選びます。SQL エディターで `BEGIN;` を実行しても同じです。どちらか一方を使います。
2. A で `UPDATE shelf SET qty=5 WHERE id=1;` を実行し、対象を確認して進めます。取引中に変更があることを示す表示を確認します。
3. A と B の両方で、先ほどの `SELECT id, qty, note FROM shelf ORDER BY id;` を実行します。A には 5 冊と 2 冊、B には 8 冊と 2 冊が見えます。B で `BEGIN;` を実行すると書き込み競合になります。
4. A で `UPDATE shelf SET qty=5 WHERE id=2;` を実行してから、`COMMIT;` で確定します。B でもう一度検索すると 5 冊ずつです。
5. A で `BEGIN;`、`UPDATE shelf SET qty=0 WHERE id=1;`、`ROLLBACK;` の順に試します。A で再検索しても 5 冊ずつです。

```mermaid
sequenceDiagram
    participant A as タブ A
    participant H as HTTP サーバー
    participant D as 共有 DB
    participant B as タブ B
    A->>H: BEGIN
    H->>D: A が書き込み権を取得
    H-->>A: active=true, dirty=false
    A->>H: UPDATE（棚 1 を 5 冊に）
    H-->>A: 409 confirm（まだ実行しない）
    A->>H: 内容を確認し confirm=true で実行
    H->>D: A の変更候補を保存
    H-->>A: active=true, dirty=true
    B->>H: SELECT
    H->>D: B の読み取り用 View を取得
    H-->>B: 確定済みの 8 冊と 2 冊
    A->>H: 棚 2 も 5 冊に変更して COMMIT
    H->>D: 変更をまとめて公開し書き込み権を解放
    H-->>A: active=false, dirty=false
    B->>H: もう一度 SELECT
    H-->>B: 5 冊と 5 冊
```

ここでは 2 種類の排他制御が働きます。一つの Web セッションには一度に一つの処理だけを認め、実行中に同じトークンで届いた要求を拒否します。別のセッション同士では、DB が書き込み権を一つだけ用意します。次の入力を待つ間、A は書き込み権を保持しますが、DB のメモリを守るロックは解放しています。このため B は各文の開始時点で確定済みの行を読めます。別の端末でも確かめてみましょう。動的ポートを使った場合は `-addr` に端末に表示された TCP のアドレスを指定します。

```sh
go run ./cmd/terradb -client -exec "SELECT id, qty, note FROM shelf ORDER BY id;"
```

明示的な取引の対象は既存表の SQL 行変更です。取引中は表定義の変更、Key-Value の更新、`COMPACT` も拒否されます。「ストレージ」のレコード件数は Key-Value の物理レコードを数えます。SQL の 2 行はここには加算されません。

## 4. エラーと切断を区別する

A で `SELECT FROM shelf;` を実行してみます。列名を期待した場所に `FROM` があり、1 行目の 8 列目で構文エラーになります。HTTP 422 が返っても `fetch` は応答そのものを受け取れます。コードと JSON 本文の両方を見ましょう。

| 観察した状態 | 意味と次の行動 |
| --- | --- |
| 200 で `rows: []` の検索結果 | 検索に成功し、一致する行が 0 件でした。 |
| 422 で `error.code` が `sql` | 文法や実行条件を確認します。構文エラーなら行と列を手掛かりに直します。取引内で先に成功した変更は残ります。 |
| 409 で `confirm` または `conflict` | 確認待ちなら実行内容を確かめます。競合なら書き手が確定または破棄するのを待ちます。 |
| 401 で `expired` | セッションが無効です。新しいセッションでは元の取引を確定できません。再接続して確定済みデータを確認します。 |
| 更新中の通信断、保存障害 | 成否が不明な場合があります。自動再送を避け、処理の終了後に対象の行を照合します。 |

ページを閉じる通知はサーバーに届かないことがあります。無操作のセッションは既定で 10 分後に期限を迎え、サーバーが未確定変更を破棄します。期限は `-web-ttl` で、通信の待ち時間は `-timeout` で指定します。通信が途切れても、既に実行中の処理は完了する可能性があります。特に `COMMIT` の成功後に応答だけが失われた場合、セッションを終了しても確定済みの変更は残ります。

ファイルに保存する場合、[WAL](phase-09.md) による復旧は SQL 行の変更が対象です。表定義や Key-Value の変更、`COMPACT` には適用されません。保存障害時には[復旧手順](../recovery.md)を参照してください。

## 5. ブラウザーでデータを安全に扱う

- **XSS** は、画面に表示したデータが意図せずコードとして働く問題です。「Key-Value」で値に `<b>本</b>` を登録して取得してみます。タグも含めた文字列として読めることを確認します。JavaScript は DB の値をテキストとして要素に入れます。HTML の組み立てに直接連結すると、ブラウザーがタグとして解釈してしまいます。
- **CSRF** は、別サイトを訪問したブラウザーに意図しない操作を送らせる問題です。ループバック宛てでも対策が必要です。サーバーは宛先の `Host` と送信元の `Origin`（方式、ホスト、ポート）を照合し、API には JSON と、セッション作成後は専用ヘッダーを要求します。別のオリジンへのアクセス許可も返しません。
- これらの対策をしても、同じマシン上の別プログラムは独自のセッションを作成できます。利用者の認証や通信の暗号化はありません。信頼できるローカル環境だけで使い、実習が終わったらサーバーを Ctrl+C で停止します。

## 6. 実際のコードを追う

A の `SELECT` を一つ選び、次の順でデータの形が変わる場所を探します。

1. [起動処理](../../cmd/terradb/main.go)の `withDB` が DB を用意し、[listen](../../cmd/terradb/server.go) が同じポインターを各サーバーへ渡します。
2. [HTTP サーバー](../../internal/web/server.go)の `Serve` が Go 標準の `net/http` の `http.Server` にハンドラーを設定します。要求が届くと `ServeHTTP` は `*http.Request` からパスやヘッダーを読み、`http.ResponseWriter` に応答を書きます。ページ本体には `html/template` を使います。
3. [画面側](../../internal/web/static/app.js)の `runSQL` と `api` で SQL が JSON になります。Go 側では [readObject](../../internal/web/json.go) が本文の上限と形式を検査し、[セッション管理](../../internal/web/sessions.go)の `acquire` が実行担当を選びます。
4. [query](../../internal/web/operations.go) では `sql.Parse` が字句と文法を調べて構文木を作ります。文の種類で確認の要否を決め、[Session.Execute](../../internal/executor/session.go) が SQL を処理します。[取引の実装](../../internal/storage/transaction.go)で `DB.View` と `Tx.View` の違いを読み、A だけに見える行がどこで選ばれるかを確かめましょう。
5. `displayRows` が整数を変換し、`respond` が JSON を返します。画面の `grid` は結果を表に、`renderTransaction` は取引状態を表示します。

同じ状況をテストで再現できます。前者は一時 DB と動的ポートで WAL の復旧から TCP・Web 間の分離、終了後の再オープンまでを確認します。後者の Race Detector には対応環境と C コンパイラが必要です。

```sh
go test -count=1 -v -run TestWebAndTCPProcesses ./cmd/terradb
go test -race -count=1 ./internal/web
```

## 確認問題

1. A と B が同じ DB を使っていても、B が A の取引を確定できないのはなぜですか。
2. A の最初の `UPDATE` の後、B の合計が 7 冊にならないのはなぜですか。
3. `null`、`"NULL"`、`""` のうち、値がないことを表すのはどれですか。
4. `COMMIT` 後に通信が切れたら、同じ移動をすぐにやり直してよいでしょうか。
5. なぜ SQL の構文エラーを捕まえるために `fetch` の通信例外だけを調べると不十分なのでしょうか。

<details>
<summary>解答例</summary>

1. タブごとに別のトークンを発行し、取引をそれぞれのセッションに結び付けるからです。
2. 変更候補を含む読み取りは書き手の A に限られます。B は確定済みの 8 冊と 2 冊を読みます。
3. JSON の `null` です。残りは長さが 4 と 0 の文字列です。
4. いいえ。応答だけが失われた可能性があります。処理の終了を確かめて両方の棚を照合します。
5. 422 の応答を受け取った場合も通信は成立します。HTTP ステータスと本文の `error` を調べます。

</details>

[Web 操作手順](../web-guide.md) · [API 仕様](../web-api.md) · [設計書](../architecture.md) · [Phase 11 の引き継ぎ](../phase-11-handoff.md)
