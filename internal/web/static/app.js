"use strict";

// Icons are static SVG paths. All database content goes through text nodes.
const paths = {
  grid: "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z",
  table: "M3 4h18v16H3zM3 9h18M3 14.5h18M10 9v11",
  terminal: "M3 6l6 6-6 6M12 18h9",
  key: "M14 13a6 6 0 1 0-3-3L3 18v3h4v-3h3v-2zM16.5 7h.1",
  disk: "M3 13l3-9h12l3 9v6H3zM3 13h18M7 16h.1M11 16h.1",
  db: "M4 6a8 3 0 1 0 16 0 8 3 0 1 0-16 0M4 6v12a8 3 0 0 0 16 0V6M4 12a8 3 0 0 0 16 0",
  clock: "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M12 6v6l4 2",
  power: "M12 2v10M6 5a9 9 0 1 0 12 0",
  branch: "M6 3v12M18 9c0 7-12 2-12 7M9 19a3 3 0 1 1-6 0 3 3 0 1 1 6 0M21 6a3 3 0 1 1-6 0 3 3 0 1 1 6 0",
  reload: "M20 4v6h-6M4 20v-6h6M4 9a8.5 8.5 0 0 1 16 0M20 15a8.5 8.5 0 0 1-16 0",
  rows: "M3 4h18v6H3zM3 14h18v6H3z",
  pie: "M10 3a9 9 0 1 0 11 11H10zM14 2a8 8 0 0 1 8 8h-8z",
  clear: "M3 14L14 3l7 7-11 11H8l-5-5zM9 9l7 7M10 21h11",
  play: "M6 4l14 8-14 8z",
  plus: "M4 12h16M12 4v16",
  search: "M17 10a7 7 0 1 1-14 0 7 7 0 1 1 14 0M15 15l6 6",
  edit: "M4 16L17 3l4 4-13 13-5 1zM14 6l4 4",
  trash: "M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7M14 10v7",
  save: "M4 3h13l4 4v14H4zM8 3v6h8V3M8 21v-8h9v8",
  layers: "M2 8l10-5 10 5-10 5zM2 12l10 5 10-5M2 16l10 5 10-5",
  x: "M6 6l12 12M18 6L6 18",
  moon: "M20 15A9 9 0 0 1 9 4a9 9 0 1 0 11 11z",
  sun: "M17 12a5 5 0 1 1-10 0 5 5 0 1 1 10 0M12 2v2M12 20v2M2 12h2M20 12h2M5 5l1 1M18 18l1 1M5 19l1-1M18 6l1-1",
  next: "M9 5l7 7-7 7",
};

const $ = id => document.getElementById(id);
const one = selector => document.querySelector(selector);
const all = selector => document.querySelectorAll(selector);
const write = (id, text) => { $(id).textContent = text; };
const count = n => BigInt(n).toLocaleString("ja-JP");
const time = date => date.toLocaleTimeString("ja-JP", {hour12:false, hour:"2-digit", minute:"2-digit", second:"2-digit"});
const pageSize = 25;
function el(tag, text, cls) {
  const node = document.createElement(tag);
  if (text !== undefined) node.textContent = text;
  if (cls) node.className = cls;
  return node;
}
function icon(name) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  svg.setAttribute("class", "icon");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("viewBox", "0 0 24 24");
  const path = document.createElementNS(svg.namespaceURI, "path");
  path.setAttribute("d", paths[name]);
  svg.append(path);
  return svg;
}
all("[data-icon]").forEach(node => node.prepend(icon(node.dataset.icon)));
function theme(dark) {
  document.documentElement.classList.toggle("dark", dark);
  $("theme").replaceChildren(icon(dark ? "sun" : "moon"));
  $("theme").ariaLabel = dark ? "ライトモード" : "ダークモード";
}
theme(matchMedia("(prefers-color-scheme: dark)").matches);
$("theme").onclick = () => theme(!document.documentElement.classList.contains("dark"));

let token, memory, tx, expiryTimer, toastTimer, busy = false;
let page = "home", tableOffset = 0, keyOffset = 0, schema = false;
let filters = {}, historyItems = [], loadedKey = null;
function notify(text) {
  clearTimeout(toastTimer);
  write("toast", text);
  $("toast").hidden = false;
  toastTimer = setTimeout(() => { $("toast").hidden = true; }, 3000);
}
function ask(question, detail) {
  const dialog = $("confirm");
  write("question", question);
  write("detail", detail);
  dialog.returnValue = "";
  dialog.showModal();
  return new Promise(resolve => {
    dialog.onclose = () => resolve(dialog.returnValue === "ok");
  });
}
all(".dismiss").forEach(button => button.onclick = () => button.closest("dialog").close());

async function action(work) {
  if (busy) return;
  busy = true;
  $("message").hidden = true;
  $("loading").hidden = false;
  $("table").disabled = true;
  $("run").disabled = $("explain").disabled = true;
  one("main").ariaBusy = "true";
  try {
    await work();
  } catch (err) {
    const pos = err.line ? `${err.line} 行 ${err.column} 列　` : "";
    write("message", pos + err.message);
    $("message").hidden = false;
    $("message").scrollIntoView({block:"nearest"});
  } finally {
    $("run").disabled = $("explain").disabled = false;
    $("table").disabled = !$("table").value;
    busy = false;
    $("loading").hidden = true;
    one("main").ariaBusy = "false";
  }
}
const bind = (id, work) => { $(id).onclick = () => action(work); };
function button(label, work, cls) {
  const node = el("button", label, cls);
  node.onclick = () => action(work);
  return node;
}
function online(yes) {
  write("connection", yes ? "接続中" : "未接続");
  $("connection").classList.toggle("on", yes);
  one(".reconnect").hidden = yes;
  $("pages").hidden = !yes;
  for (const node of all("nav button,#tx,#logout,#refresh,#openSQL")) node.disabled = !yes;
}
function disconnect(reason) {
  clearTimeout(expiryTimer);
  token = null;
  online(false);
  all("dialog[open]").forEach(d => d.close());
  write("reason", reason);
  write("expiry", "—");
  write("tx", "取引状態不明");
  $("tx").classList.remove("active");
  $("search").reset();
  filters = {};
  keyOffset = tableOffset = 0;
  $("keys").replaceChildren();
  $("contents").replaceChildren();
  $("detail").replaceChildren();
  historyItems = [];
  $("entries").replaceChildren();
  $("query").value = "";
  lineNumbers();
  resetResult();
  editKey("", "", false);
  write("compactResult", "");
}
function renderTransaction(state) {
  tx = state;
  const label = tx.active ? (tx.dirty ? "未確定の変更あり" : "取引中") : "自動コミット";
  const expires = new Date(tx.expiresAt);
  write("expiry", time(expires));
  write("txState", label);
  $("tx").replaceChildren(icon("branch"), label);
  $("tx").classList.toggle("active", tx.active);
  $("tx").title = "トランザクション管理　期限 " + time(expires);
  $("begin").hidden = tx.active;
  $("commit").hidden = $("rollback").hidden = !tx.active;
  write("txInfo", (tx.active ? "確定は COMMIT、取り消しは ROLLBACK です。" :
    "BEGIN でこのタブが書き込み権を取得します。") +
    "期限 " + time(expires) + " までに操作がないと未確定の変更は破棄されます。");
  clearTimeout(expiryTimer);
  // The server is authoritative. Do not turn an expired write into an
  // autocommit by silently starting a replacement session.
  expiryTimer = setTimeout(() => {
    write("expiry", "期限を確認");
    if (!busy) write("tx", "要更新");
  }, Math.min(2147483647, Math.max(0, expires - Date.now())));
}

async function api(op, input = {}) {
  const headers = {"Content-Type": "application/json"};
  if (token) headers["X-Terra-Session"] = token;
  let response, result;
  try {
    response = await fetch("/api/" + op, {
      method:"POST", headers, body:JSON.stringify(input), credentials:"omit", redirect:"error",
    });
    result = await response.json();
  } catch {
    const warning = "応答を確認できません。更新は成功した可能性があります。再送せず、再接続後にデータを照合してください。";
    disconnect(warning);
    throw new Error(warning);
  }
  if (result.transaction) renderTransaction(result.transaction);
  if (!response.ok) {
    if ([401, 500, 503].includes(response.status)) disconnect(result.error.message);
    throw result.error;
  }
  return result.data;
}
async function connect() {
  const info = await api("session");
  token = info.token;
  memory = info.memory;
  $("dbname").replaceChildren(icon("db"), info.name);
  $("dbname").title = info.name;
  online(true);
  await navigate("home");
}
bind("connect", connect);
bind("logout", async () => {
  if (!await ask("セッションを終了しますか？", "未確定の変更と、このタブの SQL 履歴を破棄します。")) return;
  await api("close");
  disconnect("セッションを終了しました。");
});
window.addEventListener("pagehide", () => {
  if (!token) return;
  fetch("/api/close", {
    method:"POST", keepalive:true, credentials:"omit", redirect:"error",
    headers:{"Content-Type":"application/json","X-Terra-Session":token}, body:"{}",
  }).catch(() => {}); // Server expiry also releases abandoned sessions.
  disconnect("再接続してください。");
});

async function navigate(id, tableName) {
  page = id;
  for (const node of all("nav button")) {
    if (node.dataset.page === page) {
      node.setAttribute("aria-current", "page");
      one("h1").textContent = node.textContent;
    } else node.removeAttribute("aria-current");
  }
  for (const section of all("#pages section")) section.hidden = section.id !== page;
  $("openSQL").hidden = page !== "home";
  window.scrollTo(0, 0);
  if (page === "sql") {
    $("query").focus();
    lineNumbers();
  } else {
    one("h1").focus();
    await refresh(tableName);
  }
}
all("nav button").forEach(node => node.onclick = () => action(() => navigate(node.dataset.page)));
bind("openSQL", () => navigate("sql"));
bind("openStorage", () => navigate("storage"));
bind("openTables", () => navigate("tables"));
bind("refresh", async () => { await refresh(); notify("状態を更新しました"); });
async function refresh(tableName) {
  const {tables, stats} = await api("status");
  dashboard(tables, stats);
  storage(stats);
  if (page === "tables") {
    const selection = tableName ?? $("table").value;
    $("table").replaceChildren(...tables.map(t => new Option(t.name, t.name)));
    if (tables.some(t => t.name === selection)) $("table").value = selection;
    if (tableName) { tableOffset = 0; schema = false; }
    await showTable();
  }
  if (page === "kv") await listKeys();
}
function empty(parent, text, symbol) {
  const p = el("p", text, "empty");
  if (symbol) p.prepend(icon(symbol));
  parent.replaceChildren(p);
}
function dashboard(tables, stats) {
  write("tableCount", count(tables.length));
  write("rowCount", count(tables.reduce((sum, t) => sum + t.count, 0)));
  write("keyCount", count(stats.keys));
  write("size", memory ? "—" : count(stats.size) + " B");
  write("mode", memory ? "メモリモード · 物理統計はありません" : "永続モード · ファイル統計は Key-Value 本体のみ");
  write("updated", "最終更新　" + time(new Date()));
  const head = el("div", undefined, "line list-head");
  head.append(el("span", "テーブル名"), el("span", "行数"));
  $("summary").replaceChildren(head);
  if (!tables.length) empty($("summary"), "テーブルはありません。SQL エディターの CREATE TABLE で作成できます。", "table");
  for (const t of tables.slice(0, 6)) {
    const item = button("", () => navigate("tables", t.name), "item");
    item.append(icon("table"), el("span", t.name), el("b", count(t.count)), icon("next"));
    $("summary").append(item);
  }
  write("records", memory ? "—" : count(stats.records));
  write("activeKeys", memory ? "—" : count(stats.keys));
  write("obsolete", memory ? "—" : count(stats.obsolete));
  const total = Number(stats.records);
  one(".chart").classList.toggle("filled", total > 0);
  $("live").setAttribute("stroke-dasharray", (total ? stats.keys / total * 100 : 0) + " 100");
}

function grid(parent, columns, rows) {
  const table = el("table");
  const header = table.createTHead().insertRow();
  for (const col of columns) {
    const th = el("th", col.name ?? col);
    th.scope = "col";
    if (col.type) th.append(el("small", col.type + (col.primaryKey ? " · PK" : "")));
    header.append(th);
  }
  const body = table.createTBody();
  for (const row of rows) {
    const tr = body.insertRow();
    for (const value of row) {
      const td = tr.insertCell();
      if (value === null || value === "") td.append(el("i", value === null ? "NULL" : "空文字"));
      else if (typeof value === "object") {
        td.textContent = value.int;
        td.className = "numeric";
      } else {
        td.textContent = value;
        if (typeof value === "boolean") td.className = "boolean";
      }
    }
  }
  const container = el("div", undefined, "scroll");
  container.tabIndex = 0;
  container.append(table);
  if (!rows.length) container.append(el("p", "該当する行はありません。", "empty"));
  parent.replaceChildren(container);
}
function pager(parent, offset, total, go) {
  const previous = button("前へ", () => go(Math.max(0, offset - pageSize)));
  const next = button("次へ", () => go(offset + pageSize));
  previous.disabled = offset === 0;
  next.disabled = offset + pageSize >= total;
  const group = el("div", undefined, "actions");
  group.append(previous, next);
  const range = total ? `${count(offset+1)}–${count(Math.min(offset+pageSize,total))} / ` : "";
  parent.replaceChildren(el("span", range + count(total) + " 件"), group);
}
async function showTable() {
  const name = $("table").value;
  $("rows").ariaPressed = String(!schema);
  $("schema").ariaPressed = String(schema);
  $("rows").disabled = $("schema").disabled = !name;
  $("tablePages").hidden = true;
  const parent = $("contents");
  if (!name) return empty(parent, "テーブルがありません。", "table");
  empty(parent, "取得中…");
  try {
    const data = await api("table", {name, offset:tableOffset, limit:pageSize, schemaOnly:schema});
    if (tableOffset && tableOffset >= data.total) { tableOffset = 0; return showTable(); }
    if (schema) {
      grid(parent, ["カラム名", "データ型", "PRIMARY KEY", "NULL 許可"],
        data.columns.map(c => [c.name, c.type, c.primaryKey ? "はい" : "—", c.nullable ? "はい" : "いいえ"]));
    } else {
      grid(parent, data.columns, data.rows);
      $("tablePages").hidden = false;
      pager($("tablePages"), tableOffset, data.total, offset => { tableOffset = offset; return showTable(); });
    }
  } catch (err) {
    empty(parent, "テーブルを取得できませんでした。");
    throw err;
  }
}
$("table").onchange = () => action(() => { tableOffset = 0; return showTable(); });
bind("schema", () => { schema = true; return showTable(); });
bind("rows", () => { schema = false; return showTable(); });

// Each execution is a single parsed statement. A confirmation is sent only
// after an explicit rejection (never in response to a transport error).
function resetResult() {
  write("affected", "");
  empty($("result"), "SQL を実行すると、ここに結果が表示されます。");
}
function lineNumbers() {
  const lines = $("query").value.split("\n").length;
  write("numbers", Array.from({length:Math.min(lines, 10000)}, (_, i) => i+1).join("\n"));
  $("numbers").scrollTop = $("query").scrollTop;
}
$("query").oninput = lineNumbers;
$("query").onscroll = () => { $("numbers").scrollTop = $("query").scrollTop; };
$("query").onkeydown = e => {
  if (!e.isComposing && (e.ctrlKey || e.metaKey) && e.key === "Enter") {
    e.preventDefault();
    if (!e.repeat) $("run").click();
  }
};
bind("clear", () => {
  $("query").value = "";
  lineNumbers();
  $("query").focus();
});
bind("history", () => {
  const entries = $("entries");
  entries.replaceChildren();
  if (!historyItems.length) empty(entries, "このタブの実行履歴はありません。");
  for (const sql of historyItems) {
    const item = button("", () => {
      $("query").value = sql;
      $("historyPanel").close();
      lineNumbers();
      $("query").focus();
    }, "item");
    item.append(icon("clock"), el("span", sql));
    entries.append(item);
  }
  $("historyPanel").showModal();
});

async function runSQL(explain) {
  const sql = $("query").value;
  const input = {sql, explain};
  resetResult();
  let data;
  try {
    data = await api("sql", input);
  } catch (err) {
    if (err.code !== "confirm") throw err;
    if (!await ask(err.message, sql)) return;
    data = await api("sql", {...input, confirm:true});
  }
  historyItems.unshift(sql);
  historyItems.length = Math.min(historyItems.length, 30);
  if (data.columns.length) {
    const limit = data.total > data.rows.length ? "（先頭 100 件を表示）" : "";
    write("affected", count(data.total) + " 件" + limit);
    grid($("result"), data.columns, data.rows);
  } else {
    const change = ["INSERT","UPDATE","DELETE"].includes(data.kind);
    const note = change && tx.active ? "（未確定）" : "";
    const result = change ? count(data.affected) + " 行が対象です" + note : "実行しました";
    write("affected", data.kind);
    empty($("result"), result);
  }
  notify(data.kind + " 成功");
}
bind("explain", () => runSQL(true));
bind("run", () => runSQL(false));

bind("tx", async () => {
  await api("status");
  $("transaction").showModal();
});
for (const id of ["begin","rollback","commit"]) {
  bind(id, async () => {
    $("transaction").close();
    const sql = id.toUpperCase();
    if (tx.dirty && !await ask(sql + " を実行しますか？",
      id === "commit" ? "このタブの変更を確定します。" : "このタブの未確定の変更を破棄します。")) return;
    await api("sql", {sql});
    notify(sql + " 成功");
    await refresh();
  });
}

function storage(stats) {
  const bytes = n => memory ? "—" : count(n) + " B";
  const info = [
    ["保存モード", memory ? "メモリ" : "永続"],
    ["Key-Value 件数", count(stats.keys)],
    ["ファイルサイズ", bytes(stats.size)],
    ["総レコード数", memory ? "—" : count(stats.records)],
    ["不要レコード数", memory ? "—" : count(stats.obsolete)],
    ["直近の整理前 → 整理後", stats.before === "0" ? "—" : bytes(stats.before) + " → " + bytes(stats.after)],
  ];
  $("stats").replaceChildren(...info.flatMap(([label, value]) => [el("dt", label), el("dd", value)]));
  $("compact").disabled = memory || tx.active;
  write("compactNote", memory ? "メモリモードでは物理統計と COMPACT は利用できません。" :
    "Key-Value 本体の古い値と削除記録を取り除きます。SQL の行・定義・WAL は対象外です。" +
    (tx.active ? "取引を終了してから実行してください。" : ""));
}
bind("compact", async () => {
  if (!await ask("COMPACT を実行しますか？", "Key-Value 本体を整理します。古い値と削除記録は元に戻せません。")) return;
  const data = await api("compact", {confirm:true});
  write("compactResult", "整理完了　" + count(data.before) + " B → " + count(data.after) + " B");
  notify("コンパクションが完了しました");
  await refresh();
});

// textarea normalizes CRLF to LF. Use reversible JSON string notation for
// control characters that would otherwise be altered during editing.
function field(id, escaped = $("escaped").checked) {
  const value = $(id).value;
  if (!escaped) return value;
  try {
    const parsed = JSON.parse(value);
    if (typeof parsed === "string") return parsed;
  } catch {}
  throw new Error("キーと値は二重引用符で囲んだ JSON 文字列で入力してください。");
}
function formatFields(key, value, escaped) {
  $("escaped").checked = escaped;
  $("key").value = escaped ? JSON.stringify(key) : key;
  $("value").value = escaped ? JSON.stringify(value) : value;
}
function selectKey(key, state) {
  loadedKey = key;
  $("delete").disabled = key === null;
  $("save").replaceChildren(icon("save"), key === null ? "登録" : "更新");
  write("found", state);
}
function editKey(key, value, found) {
  formatFields(key, value, /[\r\0]/.test(key + value));
  selectKey(found ? key : null, found ? (value === "" ? "登録済み · 空文字" : "登録済み") : key ? "未登録" : "新規");
}
$("escaped").onchange = () => {
  const escaped = $("escaped").checked;
  try {
    const key = field("key", !escaped);
    const value = field("value", !escaped);
    if (!escaped && /[\r\0]/.test(key+value)) throw new Error("制御文字を保持するため JSON 表示を利用してください。");
    formatFields(key, value, escaped);
  } catch (err) {
    $("escaped").checked = !escaped;
    notify(err.message);
  }
};
$("key").oninput = () => selectKey(null, "未取得");
$("value").oninput = () => { if (loadedKey !== null) write("found", "編集中"); };
async function getKey(key) {
  const data = await api("kv/get", {key});
  editKey(key, data.value, data.found);
  $("value").focus();
}
async function listKeys() {
  const list = $("keys");
  list.replaceChildren();
  $("keyPages").hidden = true;
  const {keys, total} = await api("kv/list", {...filters, offset:keyOffset, limit:pageSize});
  if (keyOffset && keyOffset >= total) { keyOffset = 0; return listKeys(); }
  if (!total) empty(list, "該当するキーはありません。", "key");
  for (const key of keys) {
    const item = button("", () => getKey(key), "item");
    item.append(icon("key"), el("span", JSON.stringify(key)), icon("next"));
    list.append(item);
  }
  $("keyPages").hidden = false;
  pager($("keyPages"), keyOffset, total, offset => { keyOffset = offset; return listKeys(); });
}
$("search").onsubmit = e => {
  e.preventDefault();
  action(() => {
    filters = {search:$("filter").value, start:$("start").value, end:$("end").value};
    keyOffset = 0;
    return listKeys();
  });
};
bind("new", () => {
  editKey("", "", false);
  $("key").focus();
});
bind("get", () => getKey(field("key")));
bind("save", async () => {
  const key = field("key"), value = field("value");
  const update = loadedKey === key;
  if (update && !await ask("値を上書きしますか？", JSON.stringify(key))) return;
  await api("kv/set", {key, value, create:!update, update});
  editKey(key, value, true);
  notify(update ? "更新しました" : "登録しました");
  await listKeys();
});
bind("delete", async () => {
  const key = field("key");
  if (key !== loadedKey || !await ask("キーを削除しますか？", JSON.stringify(key))) return;
  const {found} = await api("kv/delete", {key, confirm:true});
  editKey(key, "", false);
  notify(found ? "削除しました" : "キーが存在しません");
  await listKeys();
});

editKey("", "", false);
online(false);
action(connect);
