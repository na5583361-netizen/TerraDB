"""Optional browser check. Run from repo root with Python Playwright and Chromium."""
from contextlib import contextmanager
import os
from pathlib import Path
import shutil
import subprocess
import sys
from tempfile import TemporaryDirectory

from playwright.sync_api import sync_playwright


@contextmanager
def server():
    with TemporaryDirectory() as work:
        binary = Path(work) / ("terradb.exe" if os.name == "nt" else "terradb")
        subprocess.run(["go", "build", "-o", binary, "./cmd/terradb"], check=True)
        db = Path(work) / "library.db"
        # Real records on a disposable database for pagination and compaction.
        titles = ["銀河鉄道の夜", "こころ", "羅生門", "走れメロス", "山月記", "雪国"]
        commands = [
            "CREATE TABLE books (id INT PRIMARY KEY, title TEXT NOT NULL, stock INT, available BOOL)",
            "BEGIN",
            *(f"INSERT INTO books VALUES ({i}, '{title}', {i*2}, TRUE)" for i, title in enumerate(titles, 1)),
            *(f"INSERT INTO books VALUES ({i}, '図書 {i}', NULL, FALSE)" for i in range(7, 28)),
            "COMMIT",
            "CREATE TABLE authors (id INT PRIMARY KEY, name TEXT)",
            "INSERT INTO authors VALUES (1, '宮沢賢治')",
            "INSERT INTO authors VALUES (2, '夏目漱石')",
            "CREATE TABLE categories (id INT PRIMARY KEY, name TEXT)",
            "INSERT INTO categories VALUES (1, '文学')",
            "CREATE TABLE loans (book_id INT, returned BOOL)",
            "INSERT INTO loans VALUES (4, FALSE)",
            "CREATE TABLE shelves (id INT PRIMARY KEY, name TEXT)",
            "INSERT INTO shelves VALUES (1, '新着')",
            "SET library:name 中央図書館", "SET library:floor 1",
            "SET library:floor 2", "SET library:hours 09:00 - 18:00",
            "SET catalog:language ja", "SET catalog:limit 25",
        ]
        run = subprocess.run([binary, "-db", db], input="\n".join(commands) + "\n",
                             encoding="utf-8", stdout=subprocess.PIPE, check=True)
        assert "ERR " not in run.stdout, run.stdout
        with subprocess.Popen([binary, "-web", "-web-addr", "127.0.0.1:0", "-db", db],
                              stdout=subprocess.PIPE, text=True) as proc:
            try:
                origin = proc.stdout.readline().strip().split()[-1]
                assert origin.startswith("http://127.0.0.1:")
                yield origin
            finally:
                proc.terminate()
                proc.wait(timeout=10)


def check(browser, origin, output):
    errors = []
    context = browser.new_context(viewport={"width": 1320, "height": 840}, color_scheme="light")
    page = context.new_page()
    page.set_default_timeout(5000)
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("console", lambda msg: errors.append(msg.text) if msg.type == "error" else None)
    page.goto(origin)
    loc = page.locator

    def ready():
        loc("#loading").wait_for(state="hidden")
        assert not loc("#message").is_visible(), loc("#message").inner_text()

    def click(selector):
        page.click(selector)
        ready()

    def confirm(selector, accept=True):
        page.click(selector)
        click('#confirm button[value="' + ("ok" if accept else "cancel") + '"]')

    def nav(name):
        click(f'nav [data-page="{name}"]')
        assert loc("#" + name).is_visible()

    def screenshot(name):
        if output:
            loc("#toast").wait_for(state="hidden")
            page.mouse.move(0, 0)
            page.screenshot(path=output / (name + ".png"), full_page=True)

    def sql(statement, button="#run"):
        page.fill("#query", statement)
        click(button)

    ready()
    assert loc("#tableCount").inner_text() == "5"
    screenshot("dashboard")
    click("#openTables")
    page.select_option("#table", "books")
    ready()
    assert loc("#contents tbody tr").count() == 25
    click("#tablePages button:last-child")
    assert loc("#contents tbody tr").count() == 2
    click("#tablePages button:first-child")
    click("#schema")
    assert "PRIMARY KEY" in loc("#contents").inner_text()
    click("#rows")
    assert "銀河鉄道の夜" in loc("#contents").inner_text()
    screenshot("tables")

    nav("sql")
    query = "SELECT id, title, stock, available\nFROM books\nWHERE available = TRUE\nORDER BY stock DESC;"
    page.fill("#query", query)
    page.press("#query", "Control+Enter")
    ready()
    assert loc("#result tbody tr").count() == 6
    click("#theme")
    assert loc("html.dark").count() == 1
    screenshot("sql")
    click("#theme")
    click("#explain")
    assert "TableScan" in loc("#result").inner_text()
    click("#clear")
    click("#history")
    click("#entries button:first-child")
    assert page.input_value("#query") == query
    sql("CREATE TABLE example (id INT PRIMARY KEY, note TEXT)")
    click("#tx")
    click("#begin")
    sql("INSERT INTO example VALUES (9223372036854775807, '<b>本</b>')")
    assert "未確定" in loc("#tx").inner_text()
    click("#tx")
    screenshot("transaction")
    click("#transaction .dismiss")
    sql("SELECT * FROM example")
    assert "9223372036854775807" in loc("#result").inner_text()
    assert "<b>本</b>" in loc("#result").inner_text() and not loc("#result b").count()
    click("#tx")
    confirm("#rollback")
    sql("SELECT * FROM example")
    assert loc("#result tbody tr").count() == 0
    click("#tx")
    click("#begin")
    sql("INSERT INTO example VALUES (1, NULL)")
    # A second tab in the same browser context must see only committed rows.
    reader = page.context.new_page()
    reader.set_default_timeout(5000)
    reader.on("pageerror", lambda error: errors.append(str(error)))
    reader.goto(origin)
    reader.click("#openSQL")
    reader.fill("#query", "SELECT * FROM example")
    reader.click("#run")
    reader.wait_for_selector("#result table")
    assert reader.locator("#result tbody tr").count() == 0
    click("#tx")
    confirm("#commit")
    reader.click("#run")
    reader.wait_for_selector("#result td i")
    assert reader.locator("#result tbody tr").count() == 1
    reader.close()
    sql("INSERT INTO example VALUES (2, 'NULL')")
    sql("SELECT * FROM example")
    assert loc("#result td i").count() == 1 and loc("#result td").count() == 4

    nav("kv")
    page.fill("#filter", "library")
    click("#search button")
    assert loc("#keys button").count() == 3
    click("#keys button:last-child")
    screenshot("kv")
    page.click("#search summary")
    page.fill("#start", "library:hours")
    page.fill("#end", "library:name")
    click("#search button")
    assert loc("#keys button").count() == 2
    click("#new")
    key, value = " /? 日本語\n ", " <script>例</script>\n  "
    page.fill("#key", key)
    click("#get")
    assert loc("#found").inner_text() == "未登録"
    click("#save")
    click("#get")
    assert "空文字" in loc("#found").inner_text()
    page.fill("#value", value)
    confirm("#save")
    click("#get")
    assert page.input_value("#value") == value and page.input_value("#key") == key
    confirm("#delete", False)
    click("#get")
    assert page.input_value("#value") == value
    confirm("#delete")
    click("#get")
    assert loc("#found").inner_text() == "未登録"
    nav("storage")
    confirm("#compact")
    assert "整理完了" in loc("#compactResult").inner_text()
    screenshot("storage")
    nav("home")
    click("#refresh")
    for width in (320, 390, 768, 1024):
        page.set_viewport_size({"width": width, "height": 844})
        for name in ("home", "sql", "kv", "storage", "tables"):
            nav(name)
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), (width, name)
            if width == 390 and name == "home":
                screenshot("mobile")
    assert not errors, errors
    nav("sql")
    # Explicitly expect the two HTTP rejections in this final section.
    page.fill("#query", "SELECT FROM books")
    with page.expect_response("**/api/sql") as response:
        page.click("#run")
    assert response.value.status == 422
    loc("#message").wait_for()
    assert "1 行 8 列" in loc("#message").inner_text()
    page.fill("#query", "DROP TABLE example")
    with page.expect_response("**/api/sql") as response:
        page.click("#run")
    assert response.value.status == 409
    click('#confirm button[value="ok"]')
    assert loc("#affected").inner_text() == "DROP TABLE"
    confirm("#logout")
    assert loc("#connect").is_visible()
    click("#connect")
    assert loc("#tableCount").inner_text() == "5"
    assert all("Failed to load resource" in msg and ("409" in msg or "422" in msg)
               for msg in errors), errors
    print("Expected HTTP diagnostics:", errors)
    context.close()


if __name__ == "__main__":
    output = Path(sys.argv[1]) if len(sys.argv) > 1 else None
    if output:
        output.mkdir(parents=True, exist_ok=True)
    with server() as url, sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=shutil.which("chromium"))
        print("Chromium", browser.version)
        check(browser, url, output)
        browser.close()
        print("Browser checks passed")
