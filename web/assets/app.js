/* Baki Reminder Autopilot: the local interface.
 *
 * Every rule (the schedule, the wording, the payment links, the SMS part count)
 * lives in the Go package behind /api. This file asks for the answers and draws
 * them. It works nothing out for itself.
 *
 * Everything is built with createElement and textContent, never innerHTML: a
 * customer's name or a note is whatever the owner typed, and it goes into the
 * page as text. */
(function () {
  "use strict";

  /* ---------- helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }
  function append(parent, children) { children.forEach(function (c) { if (c) parent.appendChild(c); }); return parent; }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  function asOf() { return byId("asof").value || ""; }
  function withAsOf(path) { return path + (path.indexOf("?") < 0 ? "?" : "&") + "asOf=" + encodeURIComponent(asOf()); }

  var STAGES = ["1 · gentle", "2 · reminder", "3 · firm"];
  var DAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
  var STATUS = {
    due: ["red", "due today"], scheduled: ["green", "scheduled"], settled: ["", "settled"],
    small: ["", "below minimum"], paused: ["amber", "paused"], "opted-out": ["amber", "opted out"],
    limit: ["red", "talk in person"]
  };

  var state = null;
  var outbox = null;
  var selected = "";

  function langLabel(code) {
    for (var i = 0; i < state.langs.length; i++) if (state.langs[i].code === code) return state.langs[i].label;
    return code;
  }
  function customer(id) {
    for (var i = 0; i < state.customers.length; i++) if (state.customers[i].id === id) return state.customers[i];
    return null;
  }
  function symbol() { return state.settings.market === "PH" ? "₱" : "₹"; }
  function chip(status) { var s = STATUS[status] || ["", status]; return el("span", "chip " + s[0], s[1]); }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
    if (name === "messages") loadTemplates();
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  /* ---------- load ---------- */

  function load() {
    return Promise.all([api("GET", withAsOf("api/state")), api("GET", withAsOf("api/outbox"))]).then(function (r) {
      state = r[0];
      outbox = r[1];
      if (!byId("asof").value) byId("asof").value = state.asOf;
      draw();
    }).catch(fail);
  }

  function draw() {
    byId("data-file").textContent = state.dataFile;
    byId("data-file-full").textContent = "Your book is stored in " + state.dataFile + ". Back it up by copying that one file. Nothing in it leaves this machine.";
    byId("export-csv").href = withAsOf("api/outbox.csv");
    var owed = append(el("div"), [el("span", null, "Owed to you: "), el("strong", null, state.totalOwed)]);
    clear(byId("totals")); byId("totals").appendChild(owed);
    drawToday();
    drawCustomers();
    drawAccount();
    drawSettings();
  }

  /* ---------- today ---------- */

  function drawToday() {
    var warnings = byId("warnings"); clear(warnings);
    outbox.warnings.forEach(function (w) { warnings.appendChild(el("li", null, w)); });

    var counts = byId("counts"); clear(counts);
    [["red", outbox.due.length, "due today"], ["green", outbox.upcoming.length, "next 7 days"],
     ["amber", outbox.talk.length, "talk in person"]].forEach(function (c) {
      counts.appendChild(append(el("div", "c " + c[0]), [el("div", "n", c[1]), el("div", "l", c[2])]));
    });

    var list = byId("due-list"); clear(list);
    byId("due-empty").hidden = outbox.due.length > 0;
    outbox.due.forEach(function (it) { list.appendChild(nudgeCard(it)); });

    var up = byId("upcoming").tBodies[0]; clear(up);
    byId("upcoming-empty").hidden = outbox.upcoming.length > 0;
    outbox.upcoming.forEach(function (it) {
      var tr = el("tr");
      append(tr, [el("td", null, it.name), el("td", null, it.plan.next), el("td", null, STAGES[it.plan.stage]),
        el("td", "num", it.balance), el("td", null, it.plan.reason)]);
      up.appendChild(tr);
    });

    var talk = byId("talk").tBodies[0]; clear(talk);
    byId("talk-empty").hidden = outbox.talk.length > 0;
    outbox.talk.forEach(function (it) {
      var tr = el("tr");
      append(tr, [el("td", null, it.name), el("td", null, "+" + it.phone), el("td", "num", it.balance),
        el("td", "num", it.plan.daysOutstanding), el("td", null, it.plan.sentInCycle + " since last payment")]);
      talk.appendChild(tr);
    });
  }

  function nudgeCard(it) {
    var card = el("article", "nudge" + (it.plan.lateDays > 0 ? " late" : ""));
    var body = el("div");
    var head = append(el("div", "head"), [el("span", "name", it.name), el("span", "bal", it.balance),
      el("span", "chip", STAGES[it.plan.stage])]);
    var meta = "+" + it.phone + " · " + (it.channel === "sms" ? "SMS" : "WhatsApp") + " · " + langLabel(it.lang) +
      " · " + it.plan.daysOutstanding + " days outstanding";
    if (it.plan.lateDays > 0) meta += " · " + it.plan.lateDays + " days late";
    if (it.channel === "sms") meta += " · SMS " + it.segments.parts + " part" + (it.segments.parts === 1 ? "" : "s") + " (" + it.segments.encoding + ")";
    append(body, [head, el("div", "meta", meta)]);
    if (it.error) body.appendChild(el("p", "err", it.error));
    body.appendChild(el("div", "msg", it.message));

    var acts = el("div", "acts");
    var wa = el("a", "btn " + (it.channel === "whatsapp" ? "primary" : "ghost"), "Open in WhatsApp");
    wa.href = it.whatsAppUrl; wa.target = "_blank"; wa.rel = "noopener noreferrer";
    var sms = el("a", "btn " + (it.channel === "sms" ? "primary" : "ghost"), "Open SMS");
    sms.href = it.smsUrl;
    var copy = el("button", "btn ghost", "Copy text"); copy.type = "button";
    copy.addEventListener("click", function () {
      navigator.clipboard.writeText(it.message).then(function () { flash("Copied the message for " + it.name + ".", "ok"); }, fail);
    });
    var sent = el("button", "btn ghost", "Mark sent"); sent.type = "button";
    sent.addEventListener("click", function () {
      sent.disabled = true;
      api("POST", "api/nudge", { customerId: it.customerId, asOf: asOf() }).then(function () {
        flash("Recorded the reminder to " + it.name + ".", "ok");
        return load();
      }).catch(function (e) { sent.disabled = false; fail(e); });
    });
    append(acts, [wa, sms, copy, sent]);
    body.appendChild(acts);
    card.appendChild(body);

    var qr = el("div", "qr");
    if (it.payPayload) {
      var img = el("img");
      img.src = "api/qr.svg?customer=" + encodeURIComponent(it.customerId) + "&b=" + it.plan.balanceMinor;
      img.alt = "Payment QR code for " + it.balance;
      var dl = el("a", null, "Download to attach");
      dl.href = "api/qr.png?customer=" + encodeURIComponent(it.customerId);
      append(qr, [img, el("div", null, it.payKind === "upi" ? "UPI QR" : "QR Ph"), dl]);
    } else {
      qr.appendChild(el("span", null, "No payment code: set one up under Shop & schedule"));
    }
    card.appendChild(qr);
    return card;
  }

  /* ---------- customers ---------- */

  function drawCustomers() {
    var body = byId("customers").tBodies[0]; clear(body);
    byId("customers-empty").hidden = state.customers.length > 0;
    var rows = state.customers.slice().sort(function (a, b) { return b.aging.balanceMinor - a.aging.balanceMinor; });
    rows.forEach(function (c) {
      var tr = el("tr", c.id === selected ? "sel" : "");
      var who = el("td", null, c.name);
      if (c.note) who.appendChild(el("span", "sub2", c.note));
      var plan = el("td");
      plan.appendChild(chip(c.plan.status));
      if (c.plan.status === "scheduled") plan.appendChild(el("span", "sub2", c.plan.next));
      else if (c.plan.reason && c.plan.status !== "due") plan.appendChild(el("span", "sub2", c.plan.reason));
      var open = el("button", null, "Open"); open.type = "button";
      open.addEventListener("click", function () { select(c.id); });
      append(tr, [who, el("td", null, "+" + c.phone), el("td", null, langLabel(c.lang)), el("td", "num", c.balance),
        el("td", "num", c.aging.balanceMinor > 0 ? c.plan.daysOutstanding : ""), plan, append(el("td"), [open])]);
      body.appendChild(tr);
    });
    byId("e-sym").textContent = symbol();
  }

  function select(id) {
    selected = id;
    var c = customer(id);
    if (!c) return newCustomer();
    byId("form-title").textContent = "Edit " + c.name;
    byId("c-id").value = c.id;
    byId("c-name").value = c.name;
    byId("c-phone").value = "+" + c.phone;
    byId("c-lang").value = c.lang;
    byId("c-channel").value = c.channel;
    byId("c-promise").value = c.promiseOn || "";
    byId("c-note").value = c.note || "";
    byId("c-paused").checked = !!c.paused;
    byId("c-optout").checked = !!c.optedOut;
    byId("c-delete").hidden = false;
    drawCustomers();
    drawAccount();
    byId("account").scrollIntoView({ block: "start" });
  }

  function newCustomer() {
    selected = "";
    byId("customer-form").reset();
    byId("c-id").value = "";
    byId("c-lang").value = state.settings.defaultLang;
    byId("form-title").textContent = "Add a customer";
    byId("c-delete").hidden = true;
    drawCustomers();
    drawAccount();
  }

  function drawAccount() {
    var c = selected ? customer(selected) : null;
    byId("account").hidden = !c;
    if (!c) return;
    byId("account-title").textContent = c.name + ": " + c.balance + (c.aging.oldestUnpaidOn ? ", oldest unpaid credit from " + c.aging.oldestUnpaidOn : "");
    if (!byId("e-on").value) byId("e-on").value = asOf();
    var body = byId("entries").tBodies[0]; clear(body);
    c.entries.slice().sort(function (a, b) { return a.on < b.on ? 1 : a.on > b.on ? -1 : 0; }).forEach(function (e) {
      var del = el("button", null, "Delete"); del.type = "button";
      del.addEventListener("click", function () {
        if (!window.confirm("Delete this " + e.kind + " of " + symbol() + (e.minor / 100).toFixed(2) + " on " + e.on + "?")) return;
        api("DELETE", "api/entry?customer=" + encodeURIComponent(c.id) + "&id=" + encodeURIComponent(e.id)).then(load).catch(fail);
      });
      // minor units shown with toFixed only for display; nothing is computed here.
      append(body, [append(el("tr"), [el("td", null, e.on), el("td", e.kind === "payment" ? "pay" : "", e.kind === "payment" ? "Payment" : "Credit"),
        el("td", "num", (e.kind === "payment" ? "−" : "") + symbol() + (e.minor / 100).toFixed(2)), el("td", null, e.note), append(el("td"), [del])])]);
    });
    var hist = byId("nudges"); clear(hist);
    if (!c.nudges.length) hist.appendChild(el("li", null, "None yet."));
    c.nudges.slice().reverse().forEach(function (n) {
      hist.appendChild(el("li", null, n.on + " · " + STAGES[n.stage] + " · " + (n.channel === "sms" ? "SMS" : "WhatsApp") +
        " · balance then " + symbol() + (n.balanceMinor / 100).toFixed(2)));
    });
    byId("undo-nudge").disabled = !c.nudges.length;
  }

  byId("e-add").addEventListener("click", function () {
    api("POST", "api/entry", { customerId: selected, kind: byId("e-kind").value, amount: byId("e-amount").value,
      on: byId("e-on").value, note: byId("e-note").value }).then(function () {
      byId("e-amount").value = ""; byId("e-note").value = "";
      flash("Added to the account.", "ok");
      return load();
    }).catch(fail);
  });

  byId("undo-nudge").addEventListener("click", function () {
    api("DELETE", "api/nudge?customer=" + encodeURIComponent(selected)).then(function () {
      flash("Removed the last reminder record.", "ok");
      return load();
    }).catch(fail);
  });

  byId("customer-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    api("PUT", "api/customer", {
      id: byId("c-id").value, name: byId("c-name").value, phone: byId("c-phone").value, lang: byId("c-lang").value,
      channel: byId("c-channel").value, note: byId("c-note").value, promiseOn: byId("c-promise").value,
      paused: byId("c-paused").checked, optedOut: byId("c-optout").checked
    }).then(function (saved) {
      flash("Saved " + saved.name + ".", "ok");
      selected = saved.id;
      return load().then(function () { select(saved.id); });
    }).catch(fail);
  });
  byId("c-new").addEventListener("click", newCustomer);
  byId("c-delete").addEventListener("click", function () {
    var c = customer(selected);
    if (!c || !window.confirm("Remove " + c.name + " and their whole account?")) return;
    api("DELETE", "api/customer?id=" + encodeURIComponent(c.id)).then(function () {
      flash("Removed " + c.name + ".", "ok");
      return load().then(newCustomer);
    }).catch(fail);
  });

  /* ---------- message wording ---------- */

  function loadTemplates() {
    var lang = byId("m-lang").value || state.settings.defaultLang;
    byId("m-lang").value = lang;
    api("GET", "api/templates?lang=" + encodeURIComponent(lang)).then(drawStages).catch(fail);
  }

  function block(label, text, extra) {
    var d = el("div");
    append(d, [el("p", "k", label), el("pre", null, text), extra || null]);
    return d;
  }

  function drawStages(views) {
    var box = byId("stages"); clear(box);
    var lang = byId("m-lang").value;
    var india = state.settings.market === "IN";
    views.forEach(function (v) {
      var card = el("div", "stage");
      card.appendChild(el("h3", null, "Stage " + STAGES[v.stage]));
      var ta = el("textarea"); ta.rows = 3; ta.id = "tpl-" + v.stage;
      ta.setAttribute("aria-label", "Wording for stage " + (v.stage + 1));
      ta.placeholder = state.defaultTemplates[lang][v.stage];
      ta.value = v.own ? v.template : "";
      card.appendChild(ta);
      var forms = el("div", "forms");
      var segs = el("p", "seg-info" + (v.segmentsSms.parts > 1 ? " many" : ""),
        "SMS: " + v.segmentsSms.parts + " part" + (v.segmentsSms.parts === 1 ? "" : "s") + ", " + v.segmentsSms.encoding +
        ", " + v.segmentsSms.units + " of " + v.segmentsSms.perPart * v.segmentsSms.parts);
      append(forms, [block("Sample, WhatsApp", v.sampleWhatsApp), block("Sample, SMS", v.sampleSms, segs)]);
      if (india) {
        var idField = el("div", "field");
        var lab = el("label", null, "DLT template ID for this stage");
        lab.htmlFor = "dlt-" + v.stage;
        var inp = el("input"); inp.type = "text"; inp.id = "dlt-" + v.stage; inp.inputMode = "numeric"; inp.value = v.dltTemplateId || "";
        append(idField, [lab, append(el("div", "inp"), [inp])]);
        forms.appendChild(block("To register on DLT", v.dlt, idField));
      }
      var vars = v.waVariables.map(function (n, i) { return "{{" + (i + 1) + "}} = " + n; }).join(", ");
      forms.appendChild(block("WhatsApp template form", v.whatsApp, el("p", "seg-info", vars)));
      card.appendChild(forms);
      box.appendChild(card);
    });
  }

  byId("m-lang").addEventListener("change", loadTemplates);
  byId("m-save").addEventListener("click", function () {
    var lang = byId("m-lang").value;
    var s = JSON.parse(JSON.stringify(state.settings));
    var tpls = [0, 1, 2].map(function (i) { return byId("tpl-" + i).value.trim(); });
    if (tpls.join("") === "") delete s.templates[lang]; else s.templates[lang] = tpls;
    if (byId("dlt-0")) {
      var ids = [0, 1, 2].map(function (i) { return byId("dlt-" + i).value.trim(); });
      if (ids.join("") === "") delete s.dltTemplateIds[lang]; else s.dltTemplateIds[lang] = ids;
    }
    saveSettings(s).then(function () { flash("Saved the wording.", "ok"); loadTemplates(); });
  });

  /* ---------- settings ---------- */

  function drawSettings() {
    var s = state.settings;
    ["c-lang", "s-lang", "m-lang"].forEach(function (id) {
      var sel = byId(id);
      if (sel.options.length) return;
      state.langs.forEach(function (l) { var o = el("option", null, l.label); o.value = l.code; sel.appendChild(o); });
    });
    if (!byId("c-id").value && !selected) byId("c-lang").value = s.defaultLang;
    byId("s-shop").value = s.shop;
    byId("s-market").value = s.market;
    byId("s-lang").value = s.defaultLang;
    byId("s-vpa").value = s.upiVpa;
    byId("s-payee").value = s.upiPayee;
    byId("s-upilink").checked = s.upiLinkInWhatsApp;
    byId("s-wallet").value = s.walletNumber;
    byId("s-wname").value = s.walletName;
    byId("s-qrph").value = s.qrPh;
    byId("s-qrphamt").checked = s.qrPhAddAmount;
    byId("qrph-info").textContent = state.qrPh ? "Read your code: " + state.qrPh.merchantName + ", " + state.qrPh.city + ". The check digits are correct." : "";
    byId("s-first").value = s.cadence.firstAfterDays;
    byId("s-every").value = s.cadence.everyDays;
    byId("s-max").value = s.cadence.maxNudges;
    byId("s-min").value = state.minBalance;
    byId("s-min-sym").textContent = symbol();
    byId("s-skip").value = s.cadence.skipDates.join("\n");
    byId("s-sender").value = s.dltSender;
    var rest = byId("s-rest"); clear(rest);
    DAYS.forEach(function (d, i) {
      var cb = el("input"); cb.type = "checkbox"; cb.value = i; cb.checked = s.cadence.restDays.indexOf(i) >= 0;
      rest.appendChild(append(el("label"), [cb, document.createTextNode(" " + d)]));
    });
    marketView();
  }

  function marketView() {
    var india = byId("s-market").value === "IN";
    byId("pay-in").hidden = !india;
    byId("dlt-in").hidden = !india;
    byId("pay-ph").hidden = india;
  }
  byId("s-market").addEventListener("change", marketView);

  function saveSettings(s, minBalance) {
    return api("PUT", withAsOf("api/settings"), { settings: s, minBalance: minBalance || "" }).then(function (st) {
      state = st;
      return api("GET", withAsOf("api/outbox")).then(function (o) { outbox = o; draw(); });
    }).catch(function (e) { fail(e); throw e; });
  }

  byId("settings-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var s = JSON.parse(JSON.stringify(state.settings));
    s.shop = byId("s-shop").value;
    s.market = byId("s-market").value;
    s.defaultLang = byId("s-lang").value;
    s.upiVpa = byId("s-vpa").value;
    s.upiPayee = byId("s-payee").value;
    s.upiLinkInWhatsApp = byId("s-upilink").checked;
    s.walletNumber = byId("s-wallet").value;
    s.walletName = byId("s-wname").value;
    s.qrPh = byId("s-qrph").value.trim();
    s.qrPhAddAmount = byId("s-qrphamt").checked;
    s.dltSender = byId("s-sender").value;
    s.cadence.firstAfterDays = parseInt(byId("s-first").value, 10);
    s.cadence.everyDays = parseInt(byId("s-every").value, 10);
    s.cadence.maxNudges = parseInt(byId("s-max").value, 10);
    s.cadence.skipDates = byId("s-skip").value.split(/\s+/).filter(Boolean);
    s.cadence.restDays = Array.prototype.slice.call(byId("s-rest").querySelectorAll("input:checked"))
      .map(function (cb) { return parseInt(cb.value, 10); });
    saveSettings(s, byId("s-min").value).then(function () { flash("Settings saved.", "ok"); }, function () {});
  });

  byId("asof").addEventListener("change", load);

  load();
})();
