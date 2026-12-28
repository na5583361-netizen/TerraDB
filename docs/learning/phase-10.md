# Phase 10　2 人で同じ在庫を読む

[Phase 8](phase-08.md) では、棚 1 の本 8 冊のうち 3 冊を棚 2 に移しました。移動の途中で棚 1 だけを更新したとき、もう 1 人には何冊見えるでしょうか。今回は 2 つのクライアントを実際に起動して調べます。

## 1. ソケットとセッションを対応させる

```mermaid
flowchart LR
    a["端末 A"] <-->|TCP 接続 A| ga
    b["端末 B"] <-->|TCP 接続 B| gb
    subgraph server["サーバープロセス"]
        ga["goroutine A"] --> sa["Session A"]
        gb["goroutine B"] --> sb["Session B"]
        sa --> db["共有の storage.DB"]
        sb --> db
    end
    db -->|永続モード| disk[("データファイルと WAL")]
```

**ソケット**はプログラムが通信するための窓口です。サーバーは `net.Listen` で待ち受けます。`127.0.0.1` は自分のマシンに戻るループバックアドレス、`7432` はその中で接続先を選ぶポート番号です。クライアントは `net.DialTimeout` で接続します。サーバーは `Accept` が返す `net.Conn` でその相手と読み書きし、元の待ち受け用ソケットで次の接続を受け付けます。

**goroutine** は Go のランタイムが実行を管理する並行処理の単位です。接続ごとに 1 つ用意すると、A が次の文を入力するまで B を待たせずに済みます。各 goroutine は `executor.NewSession(db)` でセッションを作り、同じ接続の要求を順番に処理します。A の `BEGIN` と次の `UPDATE` は同じセッションに届きます。

## 2. 書き込み中に別の接続から読む

Go 1.26.0 以上で端末を 3 つ開き、それぞれリポジトリのルートに移動します。サーバー用の端末で次を実行します。

```sh
go run ./cmd/terradb -server -db :memory: -timeout 10m
```

待ち受け開始後、端末 A と B でそれぞれ次を実行します。練習中の入力待ちに備え、サーバーの受信期限を 10 分に延ばしています。

```sh
go run ./cmd/terradb -client
```

**A** で 2 行を登録し、移動を始めます。

```sql
CREATE TABLE shelf (id INT PRIMARY KEY, qty INT NOT NULL);
INSERT INTO shelf VALUES (1, 8);
INSERT INTO shelf VALUES (2, 2);
BEGIN;
UPDATE shelf SET qty=5 WHERE id=1;
SELECT * FROM shelf ORDER BY id;
```

**B** で読み取りと書き込みを試します。

```sql
SELECT * FROM shelf ORDER BY id;
BEGIN;
```

```text
id | qty
---+----
1  | 8
2  | 2
(2 rows)
ERR transaction: a write transaction is active
```

A の合計は 7 冊、B の合計は 10 冊です。`BEGIN` より前の 2 回の `INSERT` はそれぞれ自動コミット済みです。A の `UPDATE` は A の変更候補にだけ反映されました。B の `SELECT` は文の開始時点の確定済みデータを読みます。

**A** で移動を完了します。

```sql
UPDATE shelf SET qty=5 WHERE id=2;
COMMIT;
```

B でもう一度同じ `SELECT` を実行すると、今度は 5 冊ずつ見えます。

ここには 2 種類の排他制御があります。DB 全体の**書き込み権**は `BEGIN` から取引終了まで A が保持し、ほかの書き手を拒否します。一方、共有状態を守る **`sync.RWMutex`** は、確定済みの参照を取得するときや変更を公開するときなどに使います。次の要求をソケットから読み込む間はロックを解放します。

## 3. TCP のバイト列から 1 件を取り出す

TCP は順序を保ってバイト列を運びます。送信側が 1 回で書いた内容を受信側が 3 回に分けて読むことも、2 件分がまとめて届くこともあります。SQL 本文や表の表示には改行が入るため、改行が来てもメッセージの終わりとは限りません。

そこで、双方が守る通信規則（**プロトコル**）として、本文の前に長さを記録します。`GET 本` という 1 件の要求を 16 進数で見ると次のようになります。

```text
54 44  01  01  00 00 00 07   47 45 54 20 e6 9c ac
 T  D  版  種別   本文長 7      G  E  T 空白    本
```

文字は 5 個でも UTF-8 の「本」は 3 バイトなので、本文長は 7 です。ヘッダーと本文を合わせた単位を**フレーム**と呼びます。

1. [受信処理](../../internal/wire/frame.go)は `io.ReadFull` で 8 バイトのヘッダーをそろえます。版や種別を検査し、本文用のメモリを確保する前に長さを検査します。
2. 指定されたバイト数だけ読みます。途中で切れた要求は実行しません。すぐ後ろに別の要求があっても、その分は次の読み取りに残ります。
3. 返信にも同じ構造を使います。書き込みが一部だけ成功した場合、送れた分を除いた残りを同じ接続で書きます。通信に失敗したら接続を閉じます。

要求は 1 MiB、応答は 4 MiB までです。応答の種別で成功とコマンド拒否を区別できるので、`GET` の値が偶然 `ERR` から始まっても判別できます。[フレームの仕様](../tcp-protocol.md)で各種別を確認しましょう。

## 4. 切断時に残るもの

**B** で次の 3 行を実行します。

```text
BEGIN;
UPDATE shelf SET qty=0 WHERE id=1;
EXIT
```

もう一度 B を起動し、`SELECT qty FROM shelf WHERE id=1;` を送ります。答えは 5 です。終了時には `Session.Close` が未確定の変更を捨て、書き込み権を解放します。通信途絶や受信タイムアウトのときも同じです。実習後は両クライアントを `EXIT` で終了し、サーバーを Ctrl+C で停止します。

では、`COMMIT` を送ってから答えが届くまでに切断されたらどうでしょうか。永続モードでは次の順序も起こり得ます。

```mermaid
sequenceDiagram
    participant A as クライアント
    participant S as サーバー
    participant D as ストレージ
    A->>S: COMMIT
    S->>D: WAL 公開と行ファイルへの反映
    D-->>S: 確定成功
    S--xA: OK が届かない
    A->>S: 再接続して主キーで SELECT
    S-->>A: 確定済みの行
```

クライアントのタイムアウト後もサーバーが実行を続ける可能性があります。結果が分からなければ自動再送せず、処理の終了と両方の棚の値を確認します。サーバーが異常終了した場合は[復旧手順](../recovery.md)に従います。[Phase 9 の WAL](phase-09.md) は確定した行を復元できますが、相手の端末に応答が表示されたかどうかまでは記録していません。

## 5. コードで確かめる

[クライアント](../../internal/wire/client.go)の `Do` から、要求送信と応答受信を追います。[サーバー](../../cmd/terradb/server.go)では接続受付、[コマンドの実行](../../cmd/terradb/command.go)、[セッション](../../internal/executor/session.go)の終了処理を探します。[書き込み権](../../internal/storage/transaction.go)の解放は確定と取り消しの両方で必要です。

```sh
go test -count=1 -v ./internal/wire
go test -race -count=1 ./cmd/terradb ./internal/executor
```

Race Detector には対応環境と C コンパイラが必要です。共有メモリの同期漏れを調べる検査なので、別接続から未確定の値が見えないことは検索結果を比較して確認します。

## 確認問題

1. ヘッダーが最初の読み取りで 3 バイトしか届かなかったら、次に何バイト必要ですか。
2. A が `BEGIN` の後、何も更新していないとき、B は `SELECT` と `BEGIN` のどちらを実行できますか。
3. A が切断後に接続し直し、すぐ `COMMIT` すると、前の取引はどうなりますか。
4. 応答待ちでタイムアウトしたら、同じ更新を送ってよいですか。

<details>
<summary>解答例</summary>

1. ヘッダーの残り 5 バイトです。それを読んで検査してから本文長を使います。
2. `SELECT` は実行できます。`BEGIN` は A が既に書き込み権を持っているので拒否されます。
3. 新しいセッションには取引がなく、`COMMIT` は拒否されます。前のセッションの未確定変更は、そのセッションの終了時に捨てられます。
4. いいえ。更新が確定して応答だけ失われた可能性があります。処理の終了と実際のデータを確かめます。

</details>

[操作手順](../tcp-guide.md) · [設計書](../architecture.md) · [Phase 10 の引き継ぎ](../phase-10-handoff.md)
