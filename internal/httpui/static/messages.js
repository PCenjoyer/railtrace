"use strict";

// Keep the API's error strings and immutable journal evidence independent
// of the display language. Consumers must render this return value as text.
const railtraceMessagesRU = {
  "payment already authorized": "Платёж уже авторизован",
  "missing authorization": "Нет авторизации платежа",
  "currency differs from authorization": "Валюта не совпадает с валютой авторизации",
  "capture exceeds open authorization": "Списание превышает остаток резерва",
  "release exceeds open authorization": "Сумма разблокировки превышает остаток резерва",
  "refund exceeds unrefunded capture": "Сумма возврата превышает доступный остаток списания",
  "settlement exceeds outstanding capture": "Зачисление превышает сумму, которую осталось получить",
  "account balance overflow": "Остаток на счёте выходит за допустимые пределы",
  "identical delivery": "Запись уже поступала с теми же данными",
  "event ID reused with different payload": "С этим ID уже поступило событие с другими данными",
  "bank line ID reused with different payload": "С этим ID уже поступила другая строка выписки",

  "revision changed, reload before submitting":
    "Журнал изменился. Обновите страницу и повторно проверьте данные перед загрузкой.",
  "revision does not exist": "Такой версии журнала нет.",
  "journal write failed, reopen to verify last revision":
    "Не удалось подтвердить запись. Откройте журнал заново и проверьте последнюю версию.",
  "payment not found": "Платёж не найден.",
  "expected 1 to 10000 deliveries per batch": "За раз можно загрузить от 1 до 10 000 записей.",
  "local lab limit reached (500 revisions or 50000 deliveries)":
    "Журнал заполнен. Лимит составляет 500 версий или 50 000 записей.",
  "label must be 1 to 80 UTF-8 bytes":
    "В поле label укажите название загрузки длиной от 1 до 80 байт в UTF-8.",
  "batch exceeds 8 MiB": "Размер загрузки превышает 8 МиБ.",
  "batch must be UTF-8": "Сохраните файл в кодировке UTF-8.",
  "expected a JSON object": "Для загрузки нужен объект JSON.",
  "expected a single JSON object": "В загрузке должен быть ровно один объект JSON.",
  "event year exceeds 9999": "Время события в поле at выходит за пределы 9999 года.",
  "bank line year exceeds 9999": "Время операции в поле at выходит за пределы 9999 года.",

  "invalid event ID": "Некорректный идентификатор события в поле id.",
  "invalid bank line ID": "Некорректный идентификатор строки выписки в поле id.",
  "invalid payment ID": "Некорректный идентификатор платежа в поле payment.",
  "unknown event kind": "Неизвестный тип события в поле kind.",
  "amount must be between 1 and 1000000000000":
    "Значение поля amount должно быть от 1 до 1 000 000 000 000.",
  "amount must be nonzero and within ±1000000000000":
    "В поле amount укажите ненулевую сумму от −1 000 000 000 000 до 1 000 000 000 000.",
  "currency must be USD, EUR or GBP": "В поле currency укажите USD, EUR или GBP.",
  "timestamp must be positive": "Значение поля at должно быть больше нуля.",
  "amount must be integer minor units": "В поле amount укажите целое число центов или пенсов.",
  "at must be integer Unix seconds": "В поле at укажите целое число секунд с начала эпохи Unix.",
  "statement header must contain exactly id,payment,currency,amount,at":
    "Укажите в заголовке CSV ровно пять полей через запятую — id,payment,currency,amount,at.",
  "statement has no data rows": "В выписке нет строк с данными.",
  "statement header: EOF": "В файле нет заголовка CSV.",
  "wrong number of fields": "Число полей не совпадает с заголовком CSV.",
  'bare " in non-quoted-field': "Внутри поля без кавычек встретилась двойная кавычка.",
  'extraneous or missing " in quoted-field': "В поле CSV пропущена или добавлена лишняя кавычка.",

  "invalid currency": "Выберите валюту USD, EUR или GBP.",
  "supply ?rev=<current revision>": "Укажите текущую версию журнала в параметре rev.",
  "expected application/json or text/csv": "Выберите файл JSON или CSV.",
  "local hosts only": "Сервис доступен только на этом компьютере.",
  "http: request body too large": "Объём данных превышает 4 МиБ.",
  "File exceeds 4 MiB": "Файл превышает 4 МиБ.",
  "Failed to fetch": "Нет связи с сервером. Проверьте, запущен ли Railtrace.",
  "Request failed": "Не удалось выполнить запрос. Повторите попытку.",
};

// Handle Go's contextual validation messages without losing the source
// position or the exact field the operator must correct.
function messageText(text, lang) {
  if (!text || lang !== "ru") return text || "";
  const raw = String(text).trim();
  if (Object.hasOwn(railtraceMessagesRU, raw)) return railtraceMessagesRU[raw];

  const detail = raw.replace(/^statement(?: header)?: /, "");
  const position = /^(event|row|line|revision|record on line) (\d+): (.+)$/.exec(detail);
  if (position) {
    const names = {
      event: "Событие",
      row: "Строка CSV",
      line: "Строка выписки",
      revision: "Версия",
      "record on line": "Строка CSV",
    };
    return names[position[1]] + " " + position[2] + ". " + messageText(position[3], lang);
  }
  const csv = /^(?:record on line (\d+); )?parse error on line (\d+), column (\d+): (.+)$/.exec(detail);
  if (csv) {
    const start = csv[1] ? "Запись начинается в строке " + csv[1] + ". " : "";
    return start + "Строка CSV " + csv[2] + ", столбец " + csv[3] + ". " + messageText(csv[4], lang);
  }
  const limit = /^statement exceeds (\d+) rows$/.exec(detail);
  if (limit) return "В выписке допускается до " + Number(limit[1]).toLocaleString("ru-RU") + " строк.";
  const gross = /^total absolute delivery amounts exceed (\d+) minor units$/.exec(raw);
  if (gross)
    return (
      "Сумма всех записей по модулю превышает лимит в " +
      Number(gross[1]).toLocaleString("ru-RU") +
      " минимальных денежных единиц."
    );

  if (raw.startsWith("batch: ")) {
    const field = /^batch: (duplicate|json: unknown) field "(.+)"$/.exec(raw);
    if (field) {
      return (
        (field[1] === "duplicate" ? "Повторяется поле " : "Неизвестное поле ") +
        "«" +
        field[2] +
        "» в JSON."
      );
    }
    const type = /into Go struct field [^. ]+\.(\S+) of type (\S+)/.exec(raw);
    if (type) {
      const expected = { string: "строку", int64: "целое число" };
      const kind = expected[type[2]] || (type[2].startsWith("[]") ? "массив" : "корректное значение");
      return "В поле " + type[1] + " укажите " + kind + ".";
    }
    return "Проверьте синтаксис JSON и структуру загрузки.";
  }
  if (Object.hasOwn(railtraceMessagesRU, detail)) return railtraceMessagesRU[detail];
  return "Не удалось обработать запрос. Проверьте данные и повторите попытку.";
}
