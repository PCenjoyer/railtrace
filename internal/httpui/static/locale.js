"use strict";

// Only presentation is localized. Event IDs, timestamps and original labels
// remain untouched in the journal and the HTTP API.
const wording = {
  title: ["Сверка платежей", "Settlement review"],
  ledgerTitle: ["Бухгалтерские проводки", "Ledger explorer"],
  historyTitle: ["Журнал версий", "Revision journal"],
  workspace: ["Разделы", "Workspace"],
  language: ["Язык интерфейса", "Language"],
  review: ["Сверка", "Reconciliation"],
  ledger: ["Проводки", "Ledger"],
  history: ["Журнал", "Journal"],
  demo: ["Деморежим", "Local demo"],
  persistent: ["Данные сохранены", "Persistent journal"],
  sandbox: ["Демо / Тестовые данные", "Sandbox / Synthetic data"],
  working: ["Рабочий журнал", "Workspace / Persistent"],
  loading: ["Загружаем журнал…", "Replaying journal…"],
  currency: ["Валюта", "Currency"],
  export: ["Экспорт CSV", "Export CSV"],
  exportHint: ["Все валюты, суммы в центах или пенсах", "All currencies, in minor units"],
  upload: ["Импорт", "Import batch"],
  importHint: ["Проверить и загрузить CSV или JSON", "Preview CSV or JSON"],
  lastFirst: ["Для импорта перейдите к последней версии", "Return to latest revision to import"],
  timeline: ["Выбор версии", "Revision controls"],
  replay: ["Версия", "Replay"],
  previous: ["Предыдущая версия", "Previous revision"],
  next: ["Следующая версия", "Next revision"],
  chooseVersion: ["Версия журнала", "Replay revision"],
  reload: ["Обновить и открыть последнюю версию", "Reload latest revision"],
  latest: ["К последней", "Latest"],
  blank: ["Журнал пуст", "Empty journal"],
  footer: ["Сверка и анализ платежей", "Payment replay lab"],
  activity: ["Движение средств", "Cash movement"],
  expected: ["По учёту", "Ledger expected"],
  received: ["По выписке", "Bank received"],
  exposure: ["Сумма расхождений", "Unreconciled amount"],
  absolute: ["Излишки и недостачи суммируются", "Sum of absolute differences"],
  rate: ["Доля совпадений", "Match rate"],
  payments: ["Платежи", "Payments"],
  exceptions: ["Расхождения", "Exceptions"],
  matches: ["Совпадения", "Matched"],
  all: ["Все", "All"],
  find: ["Поиск по ID платежа", "Find payment ID"],
  noMovements: ["В этой версии нет движения средств", "No cash movements in this revision"],
  noResults: ["Нет записей для выбранных условий.", "No results for this filter or revision."],
  paymentID: ["ID платежа", "Payment ID"],
  status: ["Статус", "Status"],
  ledgerAmount: ["По учёту", "Ledger"],
  bank: ["По выписке", "Bank"],
  difference: ["Разница", "Difference"],
  event: ["Событие", "Event"],
  debit: ["Дебет", "Debit"],
  credit: ["Кредит", "Credit"],
  amount: ["Сумма", "Amount"],
  of: ["из", "of"],
  prevPage: ["Предыдущая страница", "Previous page"],
  nextPage: ["Следующая страница", "Next page"],
  imports: ["История загрузок", "Import history"],
  chain: ["Цепочка SHA-256", "SHA-256 chain"],
  revision: ["Версия", "Revision"],
  batch: ["Загрузка", "Batch"],
  processor: ["События", "Processor"],
  lines: ["Строки выписки", "Bank lines"],
  hash: ["Хеш записи", "Frame hash"],
  viewing: ["открыта", "viewing"],
  firstImport: [
    "Загрузите данные, чтобы начать работу с журналом.",
    "Import a batch to start a journal.",
  ],
  noBalances: ["В этой валюте пока нет остатков", "No balances in this currency"],
  skipped: ["Пропущенные записи", "Skipped deliveries"],
  first100: ["Показаны первые 100 записей", "Showing first 100"],
  postings: ["Операции по счетам", "Journal entries"],
  positive: ["Дебетовые остатки со знаком плюс", "Debit-positive balances"],
  findEntry: ["ID платежа или события", "Payment or event ID"],
  close: ["Закрыть", "Close dialog"],
  investigation: ["Разбор платежа", "Payment investigation"],
  trace: ["Разбор платежа", "Payment trace"],
  running: ["Пересчитываем варианты…", "Running isolated replays…"],
  evidence: ["События в хронологическом порядке", "Evidence by event time"],
  limited: [
    "Для пересчёта доступно до 256 связанных записей.",
    "Isolated replay limited to 256 related deliveries.",
  ],
  changes: ["Как менялся результат", "What changed"],
  whatIf: ["Что изменится, если исключить одну запись?", "What if one delivery never arrived?"],
  explain: [
    "В каждой строке показан результат без одной из записей. Совпадение подсказывает, что проверить. Исходные данные сохраняются.",
    "Each row suppresses one delivery and replays the rest. A match is a lead to investigate. No evidence is changed.",
  ],
  without: ["Без записи", "Without"],
  file: ["Выбрать файл", "Choose file"],
  sample: ["Пример задержанного зачисления", "Use delayed deposit example"],
  data: ["Данные для импорта", "Import data"],
  check: ["Проверить", "Preview"],
  save: ["Загрузить", "Append batch"],
  large: ["Размер файла превышает 4 МиБ", "File exceeds 4 MiB"],
  preview: ["Предпросмотр", "Preview only"],
  importTitle: ["Импорт данных", "Import batch"],
  saved: ["Добавлена версия", "Appended revision"],
  readError: [
    "Не удалось прочитать файл. Выберите его заново.",
    "Could not read the file. Select it again.",
  ],
  serverError: [
    "Сервер не ответил. Проверьте подключение и повторите попытку.",
    "No response from server. Check your connection and try again.",
  ],
  missing: ["Нет в выписке", "Missing"],
  short: ["Недоплата", "Short"],
  over: ["Переплата", "Over"],
  matched: ["Совпадает", "Matched"],
  bank_only: ["Только в банке", "Bank only"],
  no_row: ["Нет движения средств", "No cash row"],
  conflict: ["Конфликт", "Conflict"],
  rejected: ["Отклонено", "Rejected"],
  duplicate: ["Повтор", "Duplicate"],
  applied: ["Учтено", "Applied"],
  authorize: ["Резервирование", "Authorization"],
  capture: ["Списание", "Capture"],
  release: ["Снятие резерва", "Release"],
  settle: ["Зачисление", "Settlement"],
  refund: ["Возврат", "Refund"],
  bankLine: ["Строка выписки", "Bank line"],
  cash: ["Денежные средства", "Cash"],
  memo_hold: ["Резервы", "Memo hold"],
  memo_offset: ["Контрсчёт резервов", "Memo offset"],
  merchant_payable: ["К выплате продавцу", "Merchant payable"],
  processor_receivable: ["К получению от процессинга", "Processor receivable"],
};

function initialLanguage() {
  const preferred = new URLSearchParams(location.search).get("lang");
  if (preferred === "en" || preferred === "ru") return preferred;
  try {
    if (localStorage.getItem("railtrace.lang") === "en") return "en";
  } catch {
    /* Storage is optional in private windows. */
  }
  return "ru";
}

let language = initialLanguage();
const isRussian = () => language === "ru";
const ui = (key) => wording[key][isRussian() ? 0 : 1];
const region = () => (isRussian() ? "ru-RU" : "en-US");

function useLanguage(lang) {
  language = lang;
  try {
    localStorage.setItem("railtrace.lang", lang);
  } catch {
    /* Still usable without storage. */
  }
  const url = new URL(location.href);
  if (url.searchParams.has("lang")) {
    url.searchParams.set("lang", lang);
    history.replaceState(null, "", url);
  }
}

function versionLabel(label) {
  if (!label) return ui("blank");
  if (!isRussian()) return label;
  switch (label) {
    case "Bank statement":
      return "Банковская выписка";
    case "Split deposit":
      return "Зачисление частями";
    case "Card capture and partial bank deposit":
      return "Списание с карты и частичное зачисление";
  }
  return label
    .replace(/^(\d\d:00 UTC · )Clearing cycle$/, "$1Клиринг")
    .replace(/^(\d\d:00 UTC · )Delayed capture$/, "$1Позднее подтверждение списания")
    .replace(/^Sweep · /, "Пакетная сверка · ");
}

function formatDay(isoDate, short = false) {
  const [year, month, day] = isoDate.slice(0, 10).split("-");
  if (isRussian()) return day + "." + month + (short ? "" : "." + year);
  return short ? month + "-" + day : isoDate.slice(0, 10);
}

function dateTime(isoDate, seconds = false) {
  return formatDay(isoDate) + " " + isoDate.slice(11, seconds ? 19 : 16) + " UTC";
}
