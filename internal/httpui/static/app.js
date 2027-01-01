"use strict";
const $ = (s) => document.querySelector(s);
const escapeHTML = (s) =>
  String(s).replace(
    /[&<>"']/g,
    (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c],
  );
const badge = (s) => `<span class="badge ${s}">${escapeHTML(ui(s))}</span>`;
const iso = (t) => new Date(t * 1000).toISOString();
const icons = {
  prev: "M15 5l-7 7 7 7",
  next: "M9 5l7 7-7 7",
  end: "M5 5l8 7-8 7 M18 5v14",
  search: "M17 17l5 5 M18 10a8 8 0 1 1-16 0 8 8 0 1 1 16 0",
  close: "M6 6l12 12M6 18L18 6",
  download: "M12 3v12m-5-5 5 5 5-5M4 16v4h16v-4",
  upload: "M12 16V4m-5 5 5-5 5 5M4 16v4h16v-4",
  replay: "M3 5v6h6 M4 10a8 8 0 1 1 2 8 M12 7v5l3 2",
};
const icon = (name) =>
  `<svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${icons[name]}"/></svg>`;
let view,
  tab = "review",
  currency = "USD",
  filter = "exceptions",
  query = "",
  page = 0,
  generation = 0,
  temporary = true;
const perPage = 12;
const money = (x, code = currency) =>
  new Intl.NumberFormat(region(), { style: "currency", currency: code }).format(x / 100);
const signed = (x) => (x > 0 ? "+" : "") + money(x);
const total = (v, code = currency) =>
  v.recon.totals.find((t) => t.currency === code) || {
    expected: 0,
    actual: 0,
    exposure: 0,
    matched: 0,
    exceptions: 0,
  };
const amount = (x) => `<span class="${x ? "delta" : ""}">${signed(x)}</span>`;
const empty = (s) => `<div class="empty">${s}</div>`;
let timer;
function notice(message) {
  const t = $("#toast");
  t.hidden = false;
  t.textContent = message;
  clearTimeout(timer);
  timer = setTimeout(() => (t.hidden = true), 4500);
}
async function request(path, options) {
  let r, data;
  try {
    r = await fetch(path, options);
    data = await r.json();
  } catch {
    throw Error(ui("serverError"));
  }
  if (!r.ok) throw Error(messageText(data.error || "Request failed", language));
  return data;
}
async function load(rev) {
  const id = ++generation;
  try {
    const v = await request("/api/view" + (rev == null ? "" : "?rev=" + rev));
    if (id !== generation) return;
    view = v;
    page = 0;
    render();
  } catch (e) {
    notice(e.message);
  }
}
function render() {
  document
    .querySelectorAll("nav button")
    .forEach((b) => b.classList.toggle("active", b.dataset.tab === tab));
  const names = { review: ui("title"), ledger: ui("ledgerTitle"), history: ui("historyTitle") };
  $("#title").textContent = names[tab];
  const rev = view.revision,
    head = view.history.length;
  $("#mode").textContent = ui(temporary ? "demo" : "persistent");
  $("#eyebrow").textContent = ui(temporary ? "sandbox" : "working");
  $("#currency").hidden = tab === "history";
  $("#export").href = "/api/report.csv?rev=" + rev + "&lang=" + language;
  $("#import").disabled = head !== rev;
  $("#import").title = ui(head !== rev ? "lastFirst" : "importHint");
  $("#replay").innerHTML =
    `<div class="revname">${icon("replay")} ${ui("replay")} <b>${rev} / ${head}</b></div>
 <button class="square" title="${ui("previous")}" data-rev="${rev - 1}" ${rev === 0 ? "disabled" : ""}>${icon("prev")}</button>
 <input id="slider" aria-label="${ui("chooseVersion")}" type="range" min="0" max="${head}" value="${rev}" style="--pct:${(rev / (head || 1)) * 100}%">
 <button class="square" title="${ui("next")}" data-rev="${rev + 1}" ${rev === head ? "disabled" : ""}>${icon("next")}</button>
 <span id="revlabel">${escapeHTML(versionLabel(view.history[rev - 1]?.label))}</span>
 <button class="latest" data-rev="latest" title="${ui("reload")}">${ui("latest")} ${icon("end")}</button>`;
  $("#slider").oninput = (e) => {
    const n = +e.target.value;
    e.target.style.setProperty("--pct", (n / (head || 1)) * 100 + "%");
    $("#revlabel").textContent = versionLabel(view.history[n - 1]?.label);
    $(".revname b").textContent = n + " / " + head;
  };
  $("#slider").onchange = (e) => load(+e.target.value);
  $("#foot").textContent = isRussian()
    ? `Событий процессинга — ${view.events.length} · Строк в выписке — ${view.lines.length} · UTC`
    : `${view.events.length} processor events · ${view.lines.length} bank lines · UTC`;
  if (tab === "review") review();
  if (tab === "history") historyView();
  if (tab === "ledger") ledgerView();
}

function review() {
  const t = total(view);
  const n = t.exceptions + t.matched;
  const rate = n ? (t.matched / n) * 100 : 0;
  $("#body").innerHTML = `<section class="summary">
 <article class="chart card">
 <div class="row"><h2>${ui("activity")}</h2><span class="muted" id="date"></span></div>
 <div class="metrics"><div><small><i class="swatch"></i>${ui("expected")}</small><strong>${money(t.expected)}</strong></div><div><small><i class="swatch mint"></i>${ui("received")}</small><strong>${money(t.actual)}</strong></div></div>
 <div id="chart"></div></article>
 <article class="risk"><div class="row"><h2>${ui("exposure")}</h2><span class="code">${currency}</span></div>
 <div class="hero">${money(t.exposure)}</div>
 <small>${ui("absolute")}</small>
 <div class="rate"><span>${ui("rate")}</span><strong>${n ? rate.toLocaleString(region(), { minimumFractionDigits: 1, maximumFractionDigits: 1 }) + (isRussian() ? " %" : "%") : "—"}</strong></div>
 <div class="track"><div style="width:${rate}%"></div></div>
 <div class="counts"><span><i></i>${isRussian() ? "Совпадений — " + t.matched : t.matched + " matched"}</span><span><i></i>${isRussian() ? "Расхождений — " + t.exceptions : t.exceptions + " exceptions"}</span></div></article>
 </section>
 <section class="card queue">
 <div class="tools"><h2>${ui("payments")}</h2><div class="filters">
 <button data-filter="exceptions">${ui("exceptions")} <b>${t.exceptions}</b></button>
 <button data-filter="matched">${ui("matches")}</button><button data-filter="all">${ui("all")}</button></div>
 <label class="search">${icon("search")}<input id="query" placeholder="${ui("find")}" aria-label="${ui("find")}"></label></div>
 <div id="rows"></div></section>`;
  chart();
  search();
}

// Aggregate by event time, using applied deliveries only. Negative buckets
// render below the baseline. Hover labels retain the exact minor-unit totals.
function chart() {
  const points = [];
  view.events.forEach((e, i) => {
    if (
      e.currency === currency &&
      view.ledger.decisions[i].status === "applied" &&
      ["refund", "settle"].includes(e.kind)
    )
      points.push([e.at, e.kind === "settle" ? e.amount : -e.amount, 0]);
  });
  view.lines.forEach((l, i) => {
    if (l.currency === currency && view.recon.decisions[i].status === "applied")
      points.push([l.at, 0, l.amount]);
  });
  if (!points.length) {
    $("#chart").innerHTML = empty(ui("noMovements"));
    return;
  }
  let start = Infinity,
    end = 0;
  for (const [t] of points) {
    start = Math.min(start, t);
    end = Math.max(end, t);
  }
  const step =
    [1800, 3600, 7200, 14400, 43200, 86400, 604800, 2592000].find(
      (x) => Math.floor(end / x) - Math.floor(start / x) < 25,
    ) || Math.ceil((end - start) / 23);
  start = Math.floor(start / step) * step;
  const buckets = Array.from({ length: Math.floor((end - start) / step) + 1 }, () => [0, 0]);
  for (const [t, x, y] of points) {
    const pair = buckets[Math.floor((t - start) / step)];
    pair[0] += x;
    pair[1] += y;
  }
  const hi = Math.max(0, ...buckets.flat()),
    lo = Math.min(0, ...buckets.flat());
  const scale = 100 / (hi - lo || 1),
    baseline = -lo * scale;
  const date = formatDay(iso(start)),
    last = formatDay(iso(end));
  $("#date").textContent = date + (date === last ? "" : " – " + last) + "  UTC";
  $("#chart").innerHTML = buckets
    .map(([x, y], i) => {
      const t = iso(start + step * i);
      const title = `${dateTime(t)}\n${ui("ledgerAmount")}  ${money(x)}\n${ui("bank")}  ${money(y)}`;
      const label = step < 86400 ? t.slice(11, 16) : formatDay(t, true);
      return `<div class="pair" title="${title}">${[x, y].map((a) => `<div style="bottom:${baseline + Math.min(0, a) * scale}%;height:${Math.abs(a) * scale}%"></div>`).join("")}${i % Math.ceil(buckets.length / 6) === 0 ? `<small>${label}</small>` : ""}</div>`;
    })
    .join("");
}
function search() {
  $("#query").value = query;
  $("#query").oninput = (e) => {
    query = e.target.value;
    page = 0;
    rows();
  };
  rows();
}
function rows() {
  document
    .querySelectorAll("[data-filter]")
    .forEach((b) => b.classList.toggle("active", b.dataset.filter === filter));
  const match = (id) => id.toLowerCase().includes(query.trim().toLowerCase());
  const data =
    tab === "review"
      ? view.recon.rows
          .filter(
            (r) =>
              r.currency === currency &&
              match(r.payment) &&
              (filter === "all" || (filter === "matched") === (r.status === "matched")),
          )
          .sort((a, b) => Math.abs(b.delta) - Math.abs(a.delta))
      : view.ledger.entries
          .filter((e) => e.currency === currency && (match(e.payment) || match(e.id)))
          .reverse();
  const start = page * perPage;
  if (!data.length) {
    $("#rows").innerHTML = empty(ui("noResults"));
    return;
  }
  const reviewMode = tab === "review";
  const head = reviewMode
    ? [ui("paymentID"), ui("status"), ui("ledgerAmount"), ui("bank"), ui("difference"), ""]
    : [ui("paymentID"), ui("event"), ui("debit"), ui("credit"), ui("amount"), ""];
  $("#rows").innerHTML =
    `<div class="scroll"><table class="${reviewMode ? "payments" : ""}"><thead><tr>${head.map((x) => `<th>${x}</th>`).join("")}</tr></thead><tbody>${data
      .slice(start, start + perPage)
      .map(
        (r) =>
          `<tr data-pay="${r.payment}"><td><button class="link mono">${r.payment}</button></td>${reviewMode ? `<td>${badge(r.status)}</td><td>${money(r.expected)}</td><td>${money(r.actual)}</td><td>${amount(r.delta)}</td>` : `<td>${r.id}</td><td>${ui(r.debit)}</td><td>${ui(r.credit)}</td><td>${money(r.amount)}</td>`}<td>${icon("next")}</td></tr>`,
      )
      .join("")}</tbody></table></div>
 <div class="pager">${start + 1}–${Math.min(data.length, start + perPage)} ${ui("of")} ${data.length} <button class="square" data-page="-1" aria-label="${ui("prevPage")}" ${page ? "" : "disabled"}>${icon("prev")}</button><button class="square" aria-label="${ui("nextPage")}" data-page="1" ${start + perPage >= data.length ? "disabled" : ""}>${icon("next")}</button></div>`;
}
function historyView() {
  const hist = view.history.toReversed();
  $("#body").innerHTML =
    `<section class="card queue"><div class="tools"><h2>${ui("imports")}</h2><span class="muted">${ui("chain")} · ${isRussian() ? "Версий — " + hist.length : hist.length + " revisions"}</span></div>
 <div class="scroll"><table><thead><tr><th>${ui("revision")}</th><th>${ui("batch")}</th><th>${ui("processor")}</th><th>${ui("lines")}</th><th>${ui("hash")}</th><th></th></tr></thead><tbody>
 ${hist.map((h) => `<tr data-rev="${h.seq}"><td><button class="link">${isRussian() ? "№" : "R"}${h.seq}${h.seq === view.revision ? " · " + ui("viewing") : ""}</button></td><td>${escapeHTML(versionLabel(h.label))}</td><td>${h.events}</td><td>${h.lines}</td><td class="mono" title="${h.hash}">${h.hash.slice(0, 18)}…</td><td>${icon("next")}</td></tr>`).join("")}
 </tbody></table></div>${hist.length ? "" : empty(ui("firstImport"))}</section>`;
}
function ledgerView() {
  const balances = view.ledger.balances.filter((b) => b.currency === currency);
  const issues = [];
  for (const [list, decisions] of [
    [view.events, view.ledger.decisions],
    [view.lines, view.recon.decisions],
  ]) {
    list.forEach((e, i) => {
      if (e.currency === currency && decisions[i].status !== "applied")
        issues.push({ ...e, ...decisions[i] });
    });
  }
  $("#body").innerHTML =
    `<section class="card balances">${balances.map((b) => `<div><small>${ui(b.account)}</small><strong>${money(b.amount)}</strong></div>`).join("") || ui("noBalances")}</section>
 <details class="card"><summary>${ui("skipped")} · ${issues.length}</summary><div class="scroll"><table><tbody>${issues
   .slice(0, 100)
   .map(
     (e) =>
       `<tr data-pay="${e.payment}"><td><button class="link">${e.payment}</button></td><td>${e.id}</td><td>${badge(e.status)}</td><td>${escapeHTML(messageText(e.reason, language))}</td></tr>`,
   )
   .join("")}</tbody></table></div>${issues.length > 100 ? ui("first100") : ""}</details>
 <section class="card queue"><div class="tools"><h2>${ui("postings")}</h2><span class="muted">${ui("positive")}</span><label class="search">${icon("search")}<input id="query" aria-label="${ui("findEntry")}" placeholder="${ui("findEntry")}"></label></div><div id="rows"></div></section>`;
  search();
}
const drawer = $("#drawer"),
  editor = $("#editor");
const close = () =>
  `<button class="square" aria-label="${ui("close")}" data-close>${icon("close")}</button>`;
let investigation = 0;
async function investigate(payment) {
  const id = ++investigation;
  const row = view.recon.rows.find((r) => r.payment === payment && r.currency === currency);
  drawer.innerHTML = `<div class="row"><span class="kicker">${ui("trace")} / ${ui("revision")} ${view.revision}</span>${close()}</div>
 <div class="traceTitle"><h2 class="mono">${escapeHTML(payment)}</h2>${badge(row?.status || "no_row")}</div>
 <div class="traceStats"><div>${ui("ledgerAmount")}<strong>${money(row?.expected || 0)}</strong></div><div>${ui("bank")}<strong>${money(row?.actual || 0)}</strong></div><div>${ui("difference")}<strong>${amount(row?.delta || 0)}</strong></div></div>
 <div id="steps"></div><div id="source"></div><div id="trials">${ui("running")}</div>`;
  drawer.showModal();
  drawer.scrollTop = 0;
  let deliveries = [];
  for (const [list, decisions] of [
    [view.events, view.ledger.decisions],
    [view.lines, view.recon.decisions],
  ]) {
    list.forEach((e, i) => {
      if (e.payment === payment) deliveries.push({ ...e, ...decisions[i] });
    });
  }
  deliveries.sort((a, b) => a.at - b.at);
  $("#source").innerHTML = `<h3>${ui("evidence")}</h3>${deliveries
    .slice(0, 100)
    .map(
      (e) => `<div class="detail">
 <div><b>${ui(e.kind || "bankLine")}</b> · ${money(e.amount, e.currency)}<small class="mono">${e.id}</small><small>${dateTime(iso(e.at), true)} ${escapeHTML(messageText(e.reason, language))}</small></div>${badge(e.status)}</div>`,
    )
    .join("")}${deliveries.length > 100 ? ui("first100") : ""}`;
  try {
    const tr = await request(
      `/api/trace?rev=${view.revision}&payment=${encodeURIComponent(payment)}&currency=${currency}`,
    );
    if (id !== investigation) return;
    if (tr.limited) {
      $("#trials").textContent = ui("limited");
      return;
    }
    $("#steps").innerHTML = `<h3>${ui("changes")}</h3>${tr.steps
      .map(
        (s) => `<div class="detail">
  <button class="link" data-rev="${s.revision}">${isRussian() ? "№" : "R"}${s.revision} · ${escapeHTML(versionLabel(view.history[s.revision - 1].label))}</button>${badge(s.status)} ${amount(s.delta)}</div>`,
      )
      .join("")}`;
    $("#trials").innerHTML = `<h3>${ui("whatIf")}</h3>
  <p>${ui("explain")}</p>
  ${tr.trials.map((t) => `<div class="detail"><div>${ui("without")} <b class="mono">${t.id}</b><small>${isRussian() ? "№" : "R"}${t.revision} · ${t.payment} · ${money(t.amount, t.currency)}</small></div>${badge(t.without.status)} ${amount(t.without.delta)}</div>`).join("")}`;
  } catch (e) {
    if (id === investigation) $("#trials").textContent = e.message;
  }
}

const sample = "id,payment,currency,amount,at\nbank_84021,pay_84021,USD,328500,1773864000";
let draft = null;
function edit() {
  const canUseDemo =
    temporary && view.recon.rows.some((r) => r.payment === "pay_84021" && r.status === "missing");
  draft = null;
  editor.innerHTML = `<div class="row"><h2>${ui("importTitle")}</h2>${close()}</div><p>${isRussian() ? `Вставьте выписку в CSV или данные в JSON. Суммы указывайте в центах или пенсах, время — в секундах Unix. Проверьте результат перед загрузкой в журнал. Текущая версия — ${view.revision}.` : `Paste a bank CSV or a JSON batch. Amounts use minor units and timestamps use Unix seconds. Preview before appending to revision ${view.revision}.`}</p>
 <div class="row"><label class="btn">${ui("file")}<input hidden type="file" id="file" accept=".csv,.json"></label>${canUseDemo ? `<button class="link" id="example">${ui("sample")}</button>` : ""}</div>
 <textarea id="draft" spellcheck="false" aria-label="${ui("data")}" placeholder="id,payment,currency,amount,at"></textarea>
 <div id="preview"></div><div class="actions"><button id="check">${ui("check")}</button><button id="save" class="primary" disabled>${ui("save")}</button></div>`;
  editor.showModal();
  const input = $("#draft"),
    save = $("#save"),
    check = $("#check");
  const reset = () => {
    draft = null;
    save.disabled = true;
    $("#preview").textContent = "";
  };
  input.oninput = reset;
  if (canUseDemo)
    $("#example").onclick = () => {
      input.value = sample;
      reset();
    };
  $("#file").onchange = async (e) => {
    const file = e.target.files[0];
    if (!file) return;
    reset();
    if (file.size > 4194304) {
      input.value = "";
      $("#preview").textContent = ui("large");
      return;
    }
    try {
      input.value = await file.text();
      reset();
    } catch {
      input.value = "";
      $("#preview").textContent = ui("readError");
    }
  };
  const base = view.revision;
  check.onclick = async () => {
    reset();
    const body = input.value;
    const options = {
      method: "POST",
      headers: { "Content-Type": body.trim().startsWith("{") ? "application/json" : "text/csv" },
      body,
    };
    check.disabled = true;
    try {
      const next = await request("/api/preview?rev=" + base, options);
      if (input.value !== body || !input.isConnected) return;
      const ds = [
        ...next.ledger.decisions.slice(view.events.length),
        ...next.recon.decisions.slice(view.lines.length),
      ];
      const codes = new Set(
        [...next.events.slice(view.events.length), ...next.lines.slice(view.lines.length)].map(
          (e) => e.currency,
        ),
      );
      $("#preview").innerHTML = `<h3>${ui("preview")}</h3>${Array.from(codes)
        .map((c) => {
          const a = total(view, c),
            b = total(next, c);
          return `<p>${c} · ${isRussian() ? "Расхождения " + a.exceptions + " → " + b.exceptions : a.exceptions + " → " + b.exceptions + " exceptions"}<br><strong>${money(a.exposure, c)} → ${money(b.exposure, c)}</strong> ${isRussian() ? "сумма расхождений" : "unreconciled"}</p>`;
        })
        .join(
          "",
        )}<p>${isRussian() ? `Всего записей — ${ds.length}. Пропущено — ${ds.filter((d) => d.status !== "applied").length}. Все записи останутся в журнале.` : `${ds.length} ${ds.length === 1 ? "delivery" : "deliveries"} · ${ds.filter((d) => d.status !== "applied").length} skipped (recorded for audit)`}</p>`;
      draft = options;
      save.disabled = false;
    } catch (e) {
      if (input.isConnected) $("#preview").textContent = e.message;
    } finally {
      check.disabled = false;
    }
  };
  save.onclick = async () => {
    if (!draft || draft.body !== input.value) return;
    save.disabled = true;
    check.disabled = true;
    input.disabled = true;
    try {
      const result = await request("/api/batches?rev=" + base, draft);
      editor.close();
      await load();
      notice(ui("saved") + " " + result.revision);
    } catch (e) {
      if (input.isConnected) {
        $("#preview").textContent = e.message;
        check.disabled = false;
        input.disabled = false;
      }
    }
  };
}

document.addEventListener("click", (e) => {
  const hit = e.target.closest(
    "[data-tab],[data-filter],[data-page],[data-pay],[data-rev],[data-close]",
  );
  if (!hit) return;
  const d = hit.dataset;
  if (d.close !== undefined) {
    hit.closest("dialog").close();
    return;
  }
  if (!view) return;
  if (d.tab) {
    tab = d.tab;
    query = "";
    page = 0;
    render();
  }
  if (d.filter) {
    filter = d.filter;
    page = 0;
    rows();
  }
  if (d.page) {
    page += +d.page;
    rows();
  }
  if (d.pay) investigate(d.pay);
  if (d.rev) {
    drawer.close();
    load(d.rev === "latest" ? null : +d.rev);
  }
});
$("#currency").onchange = (e) => {
  currency = e.target.value;
  page = 0;
  if (view) render();
};
function localize() {
  document.documentElement.lang = language;
  document.title = "Railtrace · " + ui("title");
  for (const [selector, key] of Object.entries({
    nav: "workspace",
    ".lang": "language",
    "#currency": "currency",
    "#replay": "timeline",
    "#drawer": "investigation",
    "#editor": "importTitle",
  })) {
    $(selector).setAttribute("aria-label", ui(key));
  }
  document
    .querySelectorAll("[data-lang]")
    .forEach((b) => b.setAttribute("aria-pressed", String(b.dataset.lang === language)));
  document.querySelectorAll("[data-tab]").forEach((b) => (b.textContent = ui(b.dataset.tab)));
  $("#import").innerHTML = icon("upload") + " " + ui("upload");
  $("#export").innerHTML = icon("download") + " " + ui("export");
  $("#export").title = ui("exportHint");
  $("footer span").textContent = "Railtrace / " + ui("footer");
  $("#toast").hidden = true;
  if (view) render();
  else {
    $("#title").textContent = ui("title");
    $("#eyebrow").textContent = ui("working");
    $("#body").textContent = ui("loading");
  }
}
document.querySelectorAll("[data-lang]").forEach((button) => {
  button.onclick = () => {
    useLanguage(button.dataset.lang);
    localize();
  };
});
localize();
$("#import").onclick = () => {
  if (view) edit();
};
request("/healthz")
  .then((h) => {
    temporary = h.temporary;
    load();
  })
  .catch((e) => notice(e.message));
