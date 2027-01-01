const test = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const context = {};
const file = path.join(__dirname, "../internal/httpui/static/messages.js");
vm.runInNewContext(fs.readFileSync(file, "utf8"), context);
const ru = (text) => context.messageText(text, "ru");

test("English diagnostics remain unchanged and applied events have no reason", () => {
  const raw = "event 3: invalid payment ID";
  assert.equal(context.messageText(raw, "en"), raw);
  assert.equal(ru(""), "");
  assert.equal(ru(undefined), "");
});

test("Russian import diagnostics preserve field names and input positions", () => {
  assert.match(ru("row 22: amount must be integer minor units"), /22.*amount.*целое/);
  assert.match(ru("line 4: timestamp must be positive"), /выписки 4.*at/);
  assert.match(ru("event 1: unknown event kind"), /Событие 1.*kind/);
  assert.match(ru("statement: record on line 9: wrong number of fields"), /CSV 9.*полей/);
  assert.match(
    ru(
      'statement: record on line 2; parse error on line 4, column 6: extraneous or missing " in quoted-field',
    ),
    /2.*4.*6.*кавычка/,
  );
  assert.match(ru('batch: json: unknown field "ammount"'), /Неизвестное поле «ammount»/);
  assert.match(ru('batch: duplicate field "label"'), /Повторяется поле «label»/);
  assert.match(
    ru("batch: json: cannot unmarshal string into Go struct field Event.events.amount of type int64"),
    /events\.amount.*целое число/,
  );
  assert.match(ru("statement: http: request body too large"), /4 МиБ/);
});

test("Decision reasons, storage errors and unknown failures have Russian messages", () => {
  assert.match(ru("payment already authorized"), /авторизован/);
  assert.match(ru("identical delivery"), /теми же данными/);
  assert.match(ru("bank line ID reused with different payload"), /другая строка/);
  assert.match(ru("revision changed, reload before submitting"), /Обновите/);
  assert.match(ru("journal write failed, reopen to verify last revision"), /последнюю версию/);
  assert.doesNotMatch(ru("unexpected backend error"), /[a-z]/i);
  assert.doesNotMatch(ru("constructor"), /[a-z]/i);
});
