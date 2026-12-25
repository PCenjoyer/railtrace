"use strict";
const $ = (s) => document.querySelector(s);
const escapeHTML = (s) =>
  String(s).replace(
    /[&<>"']/g,
    (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c],
  );
const labels = {
  missing: "Missing",
  short: "Short",
  over: "Over",
  matched: "Matched",
  bank_only: "Bank only",
  no_row: "No cash row",
};
const badge = (s) => `<span class="badge ${s}">${escapeHTML(labels[s] || s)}</span>`;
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
  new Intl.NumberFormat("en-US", { style: "currency", currency: code }).format(x / 100);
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
  const r = await fetch(path, options);
  const data = await r.json();
  if (!r.ok) throw Error(data.error || "Request failed");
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
  const names = { review: "Settlement review", ledger: "Ledger explorer", history: "Revision journal" };
  $("#title").textContent = names[tab];
  const rev = view.revision,
    head = view.history.length;
  $("#mode").textContent = temporary ? "Local demo" : "Local journal";
  $("#eyebrow").textContent = temporary ? "SANDBOX  /  SYNTHETIC DATA" : "WORKSPACE  /  PERSISTENT";
  $("#currency").hidden = tab === "history";
  $("#export").href = "/api/report.csv?rev=" + rev;
  $("#import").disabled = head !== rev;
  $("#import").title = head !== rev ? "Return to latest revision to import" : "Preview CSV or JSON";
  $("#replay").innerHTML = `<div class="revname">${icon("replay")} Replay <b>${rev} / ${head}</b></div>
 <button class="square" title="Previous revision" data-rev="${rev - 1}" ${rev === 0 ? "disabled" : ""}>${icon("prev")}</button>
 <input id="slider" aria-label="Replay revision" type="range" min="0" max="${head}" value="${rev}" style="--pct:${(rev / (head || 1)) * 100}%">
 <button class="square" title="Next revision" data-rev="${rev + 1}" ${rev === head ? "disabled" : ""}>${icon("next")}</button>
 <span id="revlabel">${escapeHTML(view.history[rev - 1]?.label || "Empty journal")}</span>
 <button class="latest" data-rev="latest" title="Reload latest revision">Latest ${icon("end")}</button>`;
  $("#slider").oninput = (e) => {
    const n = +e.target.value;
    e.target.style.setProperty("--pct", (n / (head || 1)) * 100 + "%");
    $("#revlabel").textContent = view.history[n - 1]?.label || "Empty journal";
    $(".revname b").textContent = n + " / " + head;
  };
  $("#slider").onchange = (e) => load(+e.target.value);
  $("#foot").textContent =
    `${view.events.length} processor events  ·  ${view.lines.length} bank lines  ·  UTC`;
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
 <div class="row"><h2>Cash movement</h2><span class="muted" id="date"></span></div>
 <div class="metrics"><div><small><i class="swatch"></i>Ledger expected</small><strong>${money(t.expected)}</strong></div><div><small><i class="swatch mint"></i>Bank received</small><strong>${money(t.actual)}</strong></div></div>
 <div id="chart"></div></article>
 <article class="risk"><div class="row"><h2>Unreconciled amount</h2><span class="code">${currency}</span></div>
 <div class="hero">${money(t.exposure)}</div>
 <small>Sum of absolute differences</small>
 <div class="rate"><span>Match rate</span><strong>${n ? rate.toFixed(1) + "%" : "—"}</strong></div>
 <div class="track"><div style="width:${rate}%"></div></div>
 <div class="counts"><span><i></i>${t.matched} matched</span><span><i></i>${t.exceptions} exceptions</span></div></article>
 </section>
 <section class="card queue">
 <div class="tools"><h2>Payments</h2><div class="filters">
 <button data-filter="exceptions">Exceptions <b>${t.exceptions}</b></button>
 <button data-filter="matched">Matched</button><button data-filter="all">All</button></div>
 <label class="search">${icon("search")}<input id="query" placeholder="Find payment ID" aria-label="Search payments"></label></div>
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
    $("#chart").innerHTML = empty("No cash movements in this revision");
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
  const date = iso(start).slice(0, 10),
    last = iso(end).slice(0, 10);
  $("#date").textContent = date + (date === last ? "" : " – " + last) + "  UTC";
  $("#chart").innerHTML = buckets
    .map(([x, y], i) => {
      const t = iso(start + step * i);
      const title = `${t.slice(0, 16).replace("T", " ")} UTC\nLedger  ${money(x)}\nBank    ${money(y)}`;
      const label = step < 86400 ? t.slice(11, 16) : t.slice(5, 10);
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
    $("#rows").innerHTML = empty("No results for this filter or revision.");
    return;
  }
  const reviewMode = tab === "review";
  const head = reviewMode
    ? ["Payment ID", "Status", "Ledger", "Bank", "Difference", ""]
    : ["Payment ID", "Event", "Debit", "Credit", "Amount", ""];
  $("#rows").innerHTML =
    `<div class="scroll"><table class="${reviewMode ? "payments" : ""}"><thead><tr>${head.map((x) => `<th>${x}</th>`).join("")}</tr></thead><tbody>${data
      .slice(start, start + perPage)
      .map(
        (r) =>
          `<tr data-pay="${r.payment}"><td><button class="link mono">${r.payment}</button></td>${reviewMode ? `<td>${badge(r.status)}</td><td>${money(r.expected)}</td><td>${money(r.actual)}</td><td>${amount(r.delta)}</td>` : `<td>${r.id}</td><td>${r.debit}</td><td>${r.credit}</td><td>${money(r.amount)}</td>`}<td>${icon("next")}</td></tr>`,
      )
      .join("")}</tbody></table></div>
 <div class="pager">${start + 1}–${Math.min(data.length, start + perPage)} of ${data.length} <button class="square" data-page="-1" aria-label="Previous page" ${page ? "" : "disabled"}>${icon("prev")}</button><button class="square" aria-label="Next page" data-page="1" ${start + perPage >= data.length ? "disabled" : ""}>${icon("next")}</button></div>`;
}
function historyView() {
  const hist = view.history.toReversed();
  $("#body").innerHTML =
    `<section class="card queue"><div class="tools"><h2>Import history</h2><span class="muted">SHA-256 chain · ${hist.length} revisions</span></div>
 <div class="scroll"><table><thead><tr><th>Revision</th><th>Batch</th><th>Processor</th><th>Bank</th><th>Frame hash</th><th></th></tr></thead><tbody>
 ${hist.map((h) => `<tr data-rev="${h.seq}"><td><button class="link">R${h.seq}${h.seq === view.revision ? " · viewing" : ""}</button></td><td>${escapeHTML(h.label)}</td><td>${h.events}</td><td>${h.lines}</td><td class="mono" title="${h.hash}">${h.hash.slice(0, 18)}…</td><td>${icon("next")}</td></tr>`).join("")}
 </tbody></table></div>${hist.length ? "" : empty("Import a batch to start a journal.")}</section>`;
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
    `<section class="card balances">${balances.map((b) => `<div><small>${b.account.replaceAll("_", " ")}</small><strong>${money(b.amount)}</strong></div>`).join("") || "No balances in this currency"}</section>
 <details class="card"><summary>Skipped deliveries · ${issues.length}</summary><div class="scroll"><table><tbody>${issues
   .slice(0, 100)
   .map(
     (e) =>
       `<tr data-pay="${e.payment}"><td><button class="link">${e.payment}</button></td><td>${e.id}</td><td>${badge(e.status)}</td><td>${escapeHTML(e.reason)}</td></tr>`,
   )
   .join("")}</tbody></table></div>${issues.length > 100 ? "Showing first 100" : ""}</details>
 <section class="card queue"><div class="tools"><h2>Journal entries</h2><span class="muted">Debit-positive balances</span><label class="search">${icon("search")}<input id="query" aria-label="Find payment or event" placeholder="Payment or event ID"></label></div><div id="rows"></div></section>`;
  search();
}
const drawer = $("#drawer"),
  editor = $("#editor");
const close = `<button class="square" aria-label="Close dialog" data-close>${icon("close")}</button>`;
let investigation = 0;
async function investigate(payment) {
  const id = ++investigation;
  const row = view.recon.rows.find((r) => r.payment === payment && r.currency === currency);
  drawer.innerHTML = `<div class="row"><span class="kicker">PAYMENT TRACE / R${view.revision}</span>${close}</div>
 <div class="traceTitle"><h2 class="mono">${escapeHTML(payment)}</h2>${badge(row?.status || "no_row")}</div>
 <div class="traceStats"><div>Ledger<strong>${money(row?.expected || 0)}</strong></div><div>Bank<strong>${money(row?.actual || 0)}</strong></div><div>Difference<strong>${amount(row?.delta || 0)}</strong></div></div>
 <div id="steps"></div><div id="source"></div><div id="trials">Running isolated replays…</div>`;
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
  $("#source").innerHTML = `<h3>Evidence by event time</h3>${deliveries
    .slice(0, 100)
    .map(
      (e) => `<div class="detail">
 <div><b>${e.kind || "bank line"}</b> · ${money(e.amount, e.currency)}<small class="mono">${e.id}</small><small>${iso(e.at).slice(0, 19).replace("T", " ")} UTC ${escapeHTML(e.reason)}</small></div>${badge(e.status)}</div>`,
    )
    .join("")}${deliveries.length > 100 ? "Showing first 100" : ""}`;
  try {
    const tr = await request(
      `/api/trace?rev=${view.revision}&payment=${encodeURIComponent(payment)}&currency=${currency}`,
    );
    if (id !== investigation) return;
    if (tr.limited) {
      $("#trials").textContent = "Isolated replay limited to 256 related deliveries.";
      return;
    }
    $("#steps").innerHTML = `<h3>What changed</h3>${tr.steps
      .map(
        (s) => `<div class="detail">
  <button class="link" data-rev="${s.revision}">R${s.revision} · ${escapeHTML(view.history[s.revision - 1].label)}</button>${badge(s.status)} ${amount(s.delta)}</div>`,
      )
      .join("")}`;
    $("#trials").innerHTML = `<h3>What if one delivery never arrived?</h3>
  <p>Each row suppresses one delivery and replays the rest. A match is a lead to investigate. No evidence is changed.</p>
  ${tr.trials.map((t) => `<div class="detail"><div>Without <b class="mono">${t.id}</b><small>R${t.revision} · ${t.payment} · ${money(t.amount, t.currency)}</small></div>${badge(t.without.status)} ${amount(t.without.delta)}</div>`).join("")}`;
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
  editor.innerHTML = `<div class="row"><h2>Import batch</h2>${close}</div><p>Paste a bank CSV or a JSON batch. Amounts use minor units and timestamps use Unix seconds. Preview before appending to revision ${view.revision}.</p>
 <div class="row"><label class="btn">Choose file<input hidden type="file" id="file" accept=".csv,.json"></label>${canUseDemo ? '<button class="link" id="example">Use delayed deposit example</button>' : ""}</div>
 <textarea id="draft" spellcheck="false" aria-label="Import data" placeholder="id,payment,currency,amount,at"></textarea>
 <div id="preview"></div><div class="actions"><button id="check">Preview</button><button id="save" class="primary" disabled>Append batch</button></div>`;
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
      $("#preview").textContent = "File exceeds 4 MiB";
      return;
    }
    input.value = await file.text();
    reset();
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
      $("#preview").innerHTML = `<h3>Preview only</h3>${Array.from(codes)
        .map((c) => {
          const a = total(view, c),
            b = total(next, c);
          return `<p>${c} · ${a.exceptions} → ${b.exceptions} exceptions<br><strong>${money(a.exposure, c)} → ${money(b.exposure, c)}</strong> unreconciled</p>`;
        })
        .join(
          "",
        )}<p>${ds.length} ${ds.length === 1 ? "delivery" : "deliveries"} · ${ds.filter((d) => d.status !== "applied").length} skipped (recorded for audit)</p>`;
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
      notice("Appended revision " + result.revision);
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
$("#import").innerHTML = icon("upload") + " Import batch";
$("#export").innerHTML = icon("download") + " Export CSV";
$("#import").onclick = () => {
  if (view) edit();
};
request("/healthz")
  .then((h) => {
    temporary = h.temporary;
    load();
  })
  .catch((e) => notice(e.message));
