const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const test = require("node:test");
const vm = require("node:vm");
const asset = (name) => fs.readFileSync(path.join(__dirname, "../internal/httpui/static", name), "utf8");

function page(search = "", storage) {
  const location = new URL("http://localhost/" + search);
  const ctx = vm.createContext({
    localStorage: storage,
    URL,
    URLSearchParams,
    location,
    history: {
      replaceState(_, __, url) {
        location.href = url.href;
      },
    },
  });
  vm.runInContext(asset("locale.js"), ctx);
  return (src) => vm.runInContext(src, ctx);
}

test("Russian is the default even when browser storage is unavailable", () => {
  const read = page();
  assert.equal(read("language"), "ru");
  assert.equal(read("ui('title')"), "Сверка платежей");
  assert.equal(read("dateTime('2026-03-18T19:00:00Z')"), "18.03.2026 19:00 UTC");
  assert.equal(
    read("versionLabel('14:00 UTC · Delayed capture')"),
    "14:00 UTC · Позднее подтверждение списания",
  );
  assert.equal(read("versionLabel('Моя выписка 7')"), "Моя выписка 7");
  assert.equal(read("useLanguage('en'); language"), "en");
});

test("Preference survives reload, explicit links take priority", () => {
  const data = new Map();
  const storage = { getItem: (k) => data.get(k), setItem: (k, v) => data.set(k, v) };
  page("", storage)("useLanguage('en')");
  assert.equal(page("", storage)("language"), "en");
  const read = page("?lang=ru&test=1", storage);
  assert.equal(read("language"), "ru");
  assert.equal(read("useLanguage('en'); location.search"), "?lang=en&test=1");
});

test("All static UI keys and domain codes have both translations", () => {
  const read = page();
  const keys = new Set(Array.from(asset("app.js").matchAll(/\bui\("([^"]+)"\)/g), (m) => m[1]));
  for (const key of "review ledger history missing short over matched bank_only no_row applied rejected conflict duplicate authorize capture refund settle release cash memo_hold memo_offset merchant_payable processor_receivable".split(
    " ",
  ))
    keys.add(key);
  for (const key of keys) {
    assert.equal(read(`wording["${key}"].length`), 2, key);
    assert.ok(read(`wording["${key}"].every(Boolean)`), key);
  }
});
