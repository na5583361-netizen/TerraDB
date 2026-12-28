# TerraDB v0.12.0 の Web API

[操作ガイド](web-guide.md)・[学習資料](learning/phase-11.md)・[実装](../internal/web/operations.go)・[実例とテスト](../internal/web/operations_test.go)

管理画面専用の JSON API。SQL の構文木と実行結果、スキーマ、ストレージの統計を直接使う。[TCP v1](tcp-protocol.md) は変更しない。同時起動すると両者は同一プロセスの DB を共有する。

## 要求

- 起動時に表示されたループバック IP とポートを使う。既定は `http://127.0.0.1:8088`。全 API で **POST** を使い、読み取りも含めて SQL・キー・値・セッション情報を URL に入れない。クエリー文字列は付けない。静的配信は `/`、`/app.js`、`/style.css` の GET と HEAD のみ。
- `Host` は待ち受け先、`Origin` はその HTTP オリジンと一致させる。同じ画面からの Fetch ではブラウザーが付ける。別名の `localhost`、他サイトからの要求や Origin のない API 要求は通さない。
- `Content-Type: application/json` で UTF-8 のオブジェクトを 1 個送る。引数がなければ `{}`。圧縮、重複フィールド、未知のフィールド、大文字小文字の違い、型違い、フィールドの `null`、不正な UTF-8、単独のサロゲートを拒否する。
- タブごとに `POST /api/session` で発行された `data.token` を以降の **X-Terra-Session** ヘッダーに付ける。Cookie には保存しない。トークンを他のタブと共有すると取引も共有される。ログや永続ストレージには残さない。
- トークンと Origin 検証はクロスサイトからの操作を防ぐために使う。ローカルのプログラムは自分でセッションを作れる。ユーザー認証、権限管理、TLS はない。信頼できる端末でのみ利用する。

## 操作一覧

本文の `?` は省略可能な項目を表す。実際のフィールド名に含めない。成功時は HTTP 200 で、表の結果が `data` に入る。

| パス | JSON 本文の項目 | 結果 |
| --- | --- | --- |
| `/api/session` | `{}` | `token`、表示用 DB 名 `name`、`version`、メモリモードを表す `memory` |
| `/api/status` | `{}` | `tables` は名前順の `{name,count}` 配列。各表の行数を含む。`stats` は下記の統計 |
| `/api/table` | `name, offset?, limit?, schemaOnly?` | `columns` は宣言順の `{name,type,primaryKey,nullable}` 配列。`rows` は挿入順のページ、`total` は全行数。定義を調べる `schemaOnly:true` では行の取得を省いて `rows:[]` を返す |
| `/api/sql` | `sql, explain?, confirm?` | `kind`、列名の配列 `columns`、`rows`、更新対象行数 `affected`、表示制限前の結果行数 `total` |
| `/api/kv/list` | `search?, start?, end?, offset?, limit?` | キー文字列の配列 `keys` と条件に一致するキーの総数 `total` |
| `/api/kv/get` | `key` | `found` と文字列 `value`。未登録は `false` と `""`、空文字の登録済みデータは `true` と `""` |
| `/api/kv/set` | `key, value, create?, update?` | 成功すると `{}`。両フラグを省略すると登録または上書き |
| `/api/kv/delete` | `key, confirm` | `found` は実際に削除したときだけ `true` |
| `/api/compact` | `confirm` | 今回の整理前後のバイト数 `before`、`after` を十進文字列で返す |
| `/api/close` | `{}` | 未確定の変更を破棄し、トークンを失効させて `{}` を返す |

### 型と件数

- `offset` は 0 から始まる非負整数で既定 0。`limit` は 1〜100 の整数で既定 25。空の結果や最終ページを超えたときは空配列と総件数を返す。ページをまたいでスナップショットは固定されない。
- `rows` は列順の値の配列を行ごとに並べる。SQL の NULL は JSON の `null`、文字列の NULL は `"NULL"`、空文字は `""`。BOOL は `true` または `false`。INT は `{"int":"9223372036854775807"}` のようなオブジェクト。符号付き 64 ビットの範囲を保つため、JavaScript の Number に変換せず中の文字列を表示する。
- `stats.keys` は有効キー数。物理レコード数 `records`、不要レコード数 `obsolete`、本体のバイト数 `size`、起動後最後に成功した整理の `before` と `after` は十進文字列。整理前なら直近の 2 項目は `"0"`。メモリモードはキー数以外を `"0"` とし、整理を拒否する。統計と整理は Key-Value 本体が対象。スキーマ、SQL 行、WAL のサイズは含まない。表とキーの統計は別々に取得する。

### SQL と確認

`sql` は改行を含められる [SQL 1 文](sql-grammar.md)。`BEGIN`、`COMMIT`、`ROLLBACK` も同じ操作を使う。SELECT は SQL の LIMIT 適用後に先頭 100 行まで表示する。`total` には LIMIT 適用後の件数が入る。`{"sql":"SELECT * FROM t","explain":true}` と `{"sql":"EXPLAIN SELECT * FROM t"}` はともに実行計画を返す。EXPLAIN の対象は SELECT、UPDATE、DELETE。計画の確認で行は変更されない。

**UPDATE、DELETE FROM、DROP TABLE、キー削除、COMPACT** は `confirm:true` が必要。未確認なら実行前に HTTP 409 と `error.code="confirm"` を返す。SQL は既存のパーサーで文全体を検査し、構文木の種類で判定する。確認後に同じ対象を明示して送る。確認フラグは操作ミスを減らす目的で、権限の証明や他の書き手の排除には使えない。

例として、`{"sql":"SELECT id, note\nFROM t"}` の成功時には次の形で返す。日時と行データは形式を示す例。

```json
{
  "data": {
    "kind": "SELECT",
    "columns": ["id", "note"],
    "rows": [[{"int":"1"}, null], [{"int":"2"}, "NULL"]],
    "affected": 0,
    "total": 2
  },
  "transaction": {"active":false,"dirty":false,"expiresAt":"2026-12-28T01:00:00Z"}
}
```

### キーと値

`key` は空でない文字列、`value` は空でもよい文字列。前後の空白・改行・記号をそのまま使う。例えば `{"key":" /a?b\n","value":"","create":true}` は改行を含むキーに空文字を新規登録する。`create:true` は既存キーを、`update:true` は未登録キーを拒否する。両方の指定は不可。存在確認と書き込みを同一ロックで行う。値そのものは比較しないため、別の書き手が先に変更した値の上書きには注意する。

検索は `search` の部分一致と、`start` 以上 `end` 以下の両端を含む範囲の共通部分。範囲の空文字はその側の制限なし。大文字小文字の変換、正規化を行わず UTF-8 のバイト順で比較する。既存データに UTF-8 として表示できないキーや値があれば、置き換えて返さず対象の取得を拒否する。

## セッションと制限

`transaction.active` は取引中、`dirty` はその取引で 1 行以上を変更対象にしたことを示す。`expiresAt` は UTC の無操作期限。取引中は自分の未確定行が表の行数、ページ、SQL に反映される。他の Web セッションや TCP 接続は確定済みの内容を読む。書き手は全体で 1 セッション。取引中は所有者も DDL、キー更新・削除、整理ができない。WAL の対象は永続モードの SQL 行変更。詳細は[保証範囲](architecture.md#acid-の保証範囲)を参照。

- `-web-ttl` は既定 10 分。セッション取得後の処理が終わると期限を更新する。期限切れ、明示終了、サーバー終了で未確定変更を破棄する。HTTP 接続を閉じてもただちには失効しない。ブラウザー終了の通知が届かなければ期限まで書き込み権が残り得る。
- 同時 Web セッションは最大 64、同時処理する API 要求も最大 64。同じセッションへの処理中の重複要求は拒否する。次の要求は応答を受けてから送る。
- JSON 本文は 1 MiB、応答は JSON エスケープ後の全体で 4 MiB まで。永続キーは 64 KiB まで。画面の表示件数や通信量の上限は SQL の走査・整列に必要なメモリ全体を制限しない。[キー一覧](architecture.md#キー一覧のページ取得)は表示分をコピーし、条件があれば指定範囲の一致総数を数える。
- `-timeout` は既定 2 分で HTTP の読み書きとアイドル接続に適用する。処理中の SQL を強制停止しない。応答を受け取れなかった書き込みは **確定した可能性がある**。自動再送せず状態を照合する。保存障害時は[復旧手順](recovery.md)に従う。

## エラー

API の拒否は `data` の代わりに `error` を返す。例は `{"error":{"code":"sql","message":"unexpected character '@'","line":2,"column":8}}`。字句・構文エラーの行番号と列番号は 1 始まりで、列は Unicode のコードポイント単位。セッション取得後の操作エラーでは原則 `transaction` も返す。取得前の拒否、保存障害、明示終了では取引情報を期待しない。HTTP 自体が壊れている場合や通信断では JSON が届かないこともある。

| HTTP | code | 主な理由 |
| --- | --- | --- |
| 400 | `invalid` | 本文、引数、ページ指定が不正 |
| 401 | `expired` | トークンなし、無効または期限切れ |
| 403 | `forbidden` | 不正な Host、Origin、要求先 |
| 404 | `not_found` | 未知の API 操作 |
| 405 | `method` | HTTP メソッドが違う |
| 409 | `confirm`, `conflict`, `busy` | 確認不足、取引・書き込み競合、キーの登録条件不一致、メモリでの整理、同一セッションの処理中 |
| 413 | `too_large` | 要求が大きすぎる |
| 415 | `media` | MIME 型や符号化方式が未対応 |
| 422 | `sql`, `too_large`, `invalid` | 文法、制約、表の不在、応答上限、既存データの文字コード |
| 429 | `busy` | 要求数またはセッション数の上限 |
| 500 | `storage` | DB の読み書きに失敗。サーバーを停止して再確認が必要 |
| 503 | `shutdown` | 終了処理中 |
