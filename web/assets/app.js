/* No-Show Deposit & Policy Collector — the interface. Every figure comes from
   the local server, which replays the register; nothing is computed here but
   display formatting. User text is only ever set through textContent. */
(function () {
  "use strict";

  var state = null, selected = null, tab = "bookings";
  function byId(id) { return document.getElementById(id); }
  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text !== undefined && text !== null) e.textContent = text;
    return e;
  }
  function today() {
    var d = new Date();
    return d.getFullYear() + "-" + String(d.getMonth() + 1).padStart(2, "0") + "-" + String(d.getDate()).padStart(2, "0");
  }
  // Display only: minor units are integers, so the division here is exact.
  function money(minor, cur) {
    var neg = minor < 0; if (neg) minor = -minor;
    var whole = Math.trunc(minor / 100), frac = String(minor % 100).padStart(2, "0");
    var g = new Intl.NumberFormat(cur === "INR" ? "en-IN" : "en-US").format(whole);
    return (neg ? "-" : "") + (cur === "PHP" ? "₱" : "₹") + g + "." + frac;
  }
  function when(rfc) { return rfc ? rfc.replace("T", " ").slice(0, 16) : ""; }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) { options.headers["Content-Type"] = "application/json"; options.body = JSON.stringify(body); }
    return fetch(path, options).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (data) {
        if (!r.ok) throw new Error(data.error || ("the tool answered " + r.status));
        return data;
      });
    });
  }
  function flash(text, level) {
    var f = byId("flash"); f.textContent = text; f.setAttribute("data-level", level || "ok"); f.hidden = false;
    if (level === "bad") f.scrollIntoView({ block: "nearest" });
  }

  function load() {
    return api("GET", "api/state").then(function (s) { state = s; render(); })
      .catch(function (e) { flash("Could not load the register: " + e.message, "bad"); });
  }

  // ───── tabs ─────
  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tab = name;
    tabs.forEach(function (b) {
      var on = b.getAttribute("data-tab") === name;
      b.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + b.getAttribute("data-tab")).hidden = !on;
    });
    byId("detail").hidden = name !== "bookings" || !selected;
  }
  tabs.forEach(function (b) { b.addEventListener("click", function () { show(b.getAttribute("data-tab")); }); });

  // ───── render ─────
  function render() {
    byId("data-file").textContent = state.dataFile;
    var chain = byId("chain");
    chain.hidden = state.chain.ok;
    if (!state.chain.ok) chain.textContent = "The register fails its check at entry " + state.chain.at + ": " + state.chain.why + ". The data file was changed outside this tool. Nothing more can be recorded until you restore your backup copy.";
    renderBookings(); renderPolicies(); renderPayee(); renderNew(); renderRegister();
    if (selected) renderDetail();
    show(tab);
  }

  function stageClass(v) {
    if (v.voided) return "grey";
    if (v.warnings.length) return "amber";
    return v.stage === "settled" ? "green" : "plain";
  }

  function renderBookings() {
    var list = byId("blist"); list.textContent = "";
    byId("bookings-empty").hidden = state.bookings.length > 0;
    state.bookings.forEach(function (v) {
      var b = v.booking, cur = b.policy.currency;
      var card = el("button", "bcard" + (selected === b.ref ? " on" : "")); card.type = "button";
      var top = el("span", "top");
      top.appendChild(el("span", "ref", b.ref));
      top.appendChild(el("span", "chip " + stageClass(v), v.stage));
      card.appendChild(top);
      card.appendChild(el("span", "who", b.guest + " · check-in " + b.checkIn));
      card.appendChild(el("span", "amt", "Deposit " + money(b.depositAsked, cur) + " · received " + money(v.paid, cur)));
      if (v.warnings.length && !v.voided) card.appendChild(el("span", "wcount", v.warnings.length + " thing(s) need attention"));
      card.addEventListener("click", function () { selected = b.ref; renderBookings(); renderDetail(); show("bookings"); byId("detail").scrollIntoView({ block: "start" }); });
      list.appendChild(card);
    });
  }

  function current() {
    for (var i = 0; i < state.bookings.length; i++) if (state.bookings[i].booking.ref === selected) return state.bookings[i];
    return null;
  }

  function kv(dl, k, v, cls) { dl.appendChild(el("dt", null, k)); dl.appendChild(el("dd", cls || null, v)); }

  function renderDetail() {
    var v = current(); if (!v) { selected = null; return; }
    var b = v.booking, cur = b.policy.currency;
    byId("d-title").textContent = b.ref + " · " + b.guest;
    byId("d-sub").textContent = "Check-in " + b.checkIn + " · total " + money(b.total, cur) + " · deposit asked " + money(b.depositAsked, cur) +
      " · policy " + b.policyCode + " (" + b.policy.name + ", version " + b.policy.version + ") · mobile " + b.phone + " · prepared " + when(v.recordedAt);
    var st = byId("d-stages"); st.textContent = "";
    [["Message prepared", true], ["Marked sent by you", v.sent], ["Guest's consent logged", v.consented],
      ["Deposit recorded: " + money(v.paid, cur) + " of " + money(b.depositAsked, cur), v.paid > 0],
      ["Receipt issued for every payment", v.paid > 0 && v.unreceipted === 0], ["Outcome recorded", !!v.outcome],
      ["Refund settled", !!v.settlement && v.refundOutstanding <= 0]].forEach(function (s) {
      var li = el("li", s[1] ? "done" : "todo"); li.appendChild(el("span", "mark", s[1] ? "Done" : "Not yet")); li.appendChild(document.createTextNode(" " + s[0])); st.appendChild(li);
    });
    var w = byId("d-warns"); w.textContent = "";
    v.warnings.forEach(function (t) { w.appendChild(el("li", null, t)); });

    var sd = byId("d-settle"); sd.textContent = "";
    if (v.settlement) {
      var s = v.settlement, box = el("div", "result-primary");
      box.appendChild(el("div", "k", s.outcome === "stayed" ? "Deposit applied to the bill" : "Refund the policy promises"));
      box.appendChild(el("div", "v", money(s.outcome === "stayed" ? s.appliedToBill : s.refundDue, cur)));
      box.appendChild(el("div", "sub", "Rule applied, as the guest was told it: \u201c" + s.rule + "\u201d"));
      var dl = el("dl", "kvs");
      if (s.daysBefore !== undefined && s.daysBefore !== null) kv(dl, "Notice given", s.daysBefore + " calendar day(s) before check-in (notice on " + v.outcome.event.on + ")");
      kv(dl, "Received", money(s.paid, cur));
      if (s.outcome !== "stayed") {
        kv(dl, "Governed by the policy", money(s.base, cur) + " × " + s.pct + "% = " + money(s.onPolicy, cur));
        if (s.excess) kv(dl, "Paid above the deposit, refundable in full", money(s.excess, cur));
        kv(dl, "You keep", money(s.kept, cur));
        kv(dl, "Refunded so far", money(v.refunded, cur));
        kv(dl, "Still owed to the guest", money(v.refundOutstanding, cur), v.refundOutstanding > 0 ? "bad" : null);
      }
      if (s.roundingNote) kv(dl, "Rounding", s.roundingNote);
      box.appendChild(dl);
      sd.appendChild(box);
    }

    byId("d-msg").value = v.message;
    byId("d-wa").href = v.whatsapp;
    byId("d-sms").href = v.sms;
    byId("d-upi").hidden = !v.upi;
    if (v.upi) { byId("d-upilink").href = v.upi; byId("d-upitext").value = v.upi; }
    document.querySelectorAll(".cur").forEach(function (c) { c.textContent = "in " + (cur === "PHP" ? "pesos (₱)" : "rupees (₹)"); });
    var blocked = v.voided || !state.chain.ok;
    document.querySelectorAll("#detail details.rec").forEach(function (d) { d.hidden = blocked; });
    var codeIn = byId("c-code"); codeIn.placeholder = "e.g. " + b.policyCode;

    var lines = byId("d-lines"); lines.textContent = "";
    if (!v.lines.length) lines.appendChild(el("p", "empty", "Nothing recorded yet beyond the prepared message."));
    v.lines.forEach(function (ln) { lines.appendChild(lineCard(ln, cur, blocked)); });
  }

  var kindName = { sent: "Marked sent", consent: "Consent", payment: "Payment received", receipt: "Receipt issued", outcome: "Outcome", refund: "Refund paid" };
  var outcomeName = { cancelled: "Guest cancelled", noshow: "No-show", stayed: "Guest stayed" };

  function describe(ln, cur) {
    var e = ln.event;
    switch (ln.kind) {
      case "sent": return "By " + e.channel + ", on " + e.on + " (as you stated)";
      case "consent": return "Code " + e.code + " by " + e.channel + " on " + e.on + ": \u201c" + e.words + "\u201d";
      case "payment": case "refund": return money(e.amount, cur) + " by " + e.method.toUpperCase() + (e.reference ? ", ref " + e.reference : "") + ", on " + e.on + " (as you stated)";
      case "receipt": return "R-" + String(ln.receipt.no).padStart(4, "0") + " for the payment in entry " + ln.receipt.payment;
      case "outcome": return outcomeName[e.outcome] + ", " + (e.outcome === "cancelled" ? "notice given on " : "on ") + e.on;
    }
    return "";
  }

  function lineCard(ln, cur, blocked) {
    var c = el("div", "line" + (ln.voidedBy ? " voided" : ""));
    var h = el("div", "lh");
    h.appendChild(el("span", "seq", "#" + ln.seq));
    h.appendChild(el("strong", null, kindName[ln.kind]));
    if (ln.voidedBy) h.appendChild(el("span", "chip grey", "VOID"));
    c.appendChild(h);
    c.appendChild(el("p", "what", describe(ln, cur)));
    c.appendChild(el("p", "meta", "Recorded " + when(ln.recordedAt)));
    if (ln.voidedBy) c.appendChild(el("p", "meta", "Voided by entry " + ln.voidedBy + ": " + ln.voidWhy));
    if (ln.voidedBy || blocked) return c;
    var acts = el("div", "acts");
    if (ln.kind === "payment" && !ln.receiptNo) {
      var ib = el("button", "btn primary small", "Issue receipt"); ib.type = "button";
      ib.addEventListener("click", function () { post("receipt", { payment: ln.seq }, "Receipt issued."); });
      acts.appendChild(ib);
    }
    if (ln.kind === "receipt" || (ln.kind === "payment" && ln.receiptNo)) {
      var no = ln.kind === "receipt" ? ln.receipt.no : ln.receiptNo;
      var pb = el("button", "btn ghost small", "Print receipt R-" + String(no).padStart(4, "0")); pb.type = "button";
      pb.addEventListener("click", function () { printReceipt(no); });
      acts.appendChild(pb);
    }
    acts.appendChild(voidForm(ln.seq));
    c.appendChild(acts);
    return c;
  }

  function voidForm(seq) {
    var d = el("details", "voider"); d.appendChild(el("summary", null, "Void this entry"));
    var f = el("form", "voidform");
    var id = "void-" + seq, lab = el("label", null, "Why is it wrong?"); lab.htmlFor = id;
    var inp = el("input"); inp.type = "text"; inp.id = id; inp.required = true;
    var btn = el("button", "btn ghost small", "Void entry " + seq); btn.type = "submit";
    f.appendChild(lab); f.appendChild(inp); f.appendChild(btn);
    f.addEventListener("submit", function (ev) { ev.preventDefault(); post("void", { target: seq, reason: inp.value }, "Entry " + seq + " voided. It stays in the register, marked."); });
    d.appendChild(f);
    return d;
  }

  function post(action, body, ok) {
    return api("POST", "api/" + action, body).then(function () { flash(ok); return load(); })
      .catch(function (e) { flash(e.message, "bad"); throw e; });
  }

  // Record forms. "Today" is taken when the form is opened, not when the page loaded.
  document.querySelectorAll("#detail details.rec").forEach(function (d) {
    d.addEventListener("toggle", function () {
      if (d.open) d.querySelectorAll("input[type=date]").forEach(function (i) { i.value = today(); i.max = today(); });
      if (d.open) byId("o-o").dispatchEvent(new Event("change")); // a reset form keeps its old date label otherwise
    });
  });
  document.querySelectorAll("form.recform").forEach(function (f) {
    f.addEventListener("submit", function (ev) {
      ev.preventDefault();
      var body = { ref: selected };
      new FormData(f).forEach(function (val, key) { body[key] = String(val); });
      var action = f.getAttribute("data-action");
      post(action, body, { sent: "Marked as sent by you.", consent: "Consent logged.", payment: "Payment recorded. Issue a receipt from the list below.", outcome: "Outcome recorded.", refund: "Refund recorded." }[action])
        .then(function () { f.reset(); f.closest("details").open = false; }, function () {});
    });
  });
  byId("o-o").addEventListener("change", function () {
    byId("o-on-label").textContent = this.value === "cancelled" ? "Date the guest told you they were cancelling" : "Check-in day";
  });
  byId("d-copy").addEventListener("click", function () {
    var t = byId("d-msg"); t.select();
    (navigator.clipboard ? navigator.clipboard.writeText(t.value) : Promise.reject()).then(function () { flash("Message copied. Paste it into your chat yourself."); }, function () { flash("Select the text and copy it yourself.", "bad"); });
  });

  // ───── printing ─────
  function printSheet(build) {
    var area = byId("print-area"); area.textContent = ""; build(area); window.print();
  }
  function policyList(parent, lines) { var ul = el("ul", "plines"); lines.forEach(function (l) { ul.appendChild(el("li", null, l)); }); parent.appendChild(ul); }

  byId("d-printpolicy").addEventListener("click", function () {
    var v = current(); if (!v) return; var b = v.booking, cur = b.policy.currency;
    printSheet(function (a) {
      a.appendChild(el("h2", null, b.payee.property + " · cancellation policy " + b.policyCode));
      a.appendChild(el("p", null, "Booking " + b.ref + " for " + b.guest + ", check-in " + b.checkIn + ", total " + money(b.total, cur) + ", deposit asked " + money(b.depositAsked, cur) + "."));
      policyList(a, v.policyLines);
      a.appendChild(el("p", "sign", "I have read this policy (code " + b.policyCode + ") and agree to it."));
      a.appendChild(el("p", "sign", "Guest signature: ______________________   Date: ____________"));
    });
  });

  function printReceipt(no) {
    api("GET", "api/receipt?no=" + no).then(function (r) {
      var b = r.booking;
      printSheet(function (a) {
        if (r.voided) a.appendChild(el("p", "voidstamp", "VOID: " + r.voidWhy));
        a.appendChild(el("h2", null, "Deposit acknowledgement " + r.no));
        a.appendChild(el("p", null, b.payee.property));
        var dl = el("dl", "kvs");
        kv(dl, "Received from", b.guest + " (" + b.phone + ")");
        kv(dl, "For booking", b.ref + ", check-in " + b.checkIn + ", total " + money(b.total, b.policy.currency));
        kv(dl, "Amount received", r.amount);
        kv(dl, "Paid by", r.payment.method.toUpperCase() + (r.payment.reference ? ", reference " + r.payment.reference : ""));
        kv(dl, "Received on", r.payment.on + " (as recorded by the property)");
        kv(dl, "Issued", when(r.issuedAt));
        kv(dl, "Policy agreed", r.consent ? "Code " + r.consent.code + ", by " + r.consent.channel + " on " + r.consent.on + ": \u201c" + r.consent.words + "\u201d" : "NO CONSENT TO THE POLICY IS LOGGED");
        a.appendChild(dl);
        a.appendChild(el("h3", null, "Cancellation policy " + b.policyCode));
        policyList(a, r.policyLines);
        a.appendChild(el("p", "fine", "This acknowledgement uses this tool's own layout. It is not a tax invoice or GST receipt voucher (India), nor a BIR-registered invoice or receipt (Philippines). Ask your accountant whether one of those is also required."));
      });
    }).catch(function (e) { flash(e.message, "bad"); });
  }

  // ───── policies ─────
  function renderPolicies() {
    var list = byId("pol-list"); list.textContent = "";
    byId("pol-empty").hidden = state.policies.length > 0;
    state.policies.slice().reverse().forEach(function (p) {
      var c = el("div", "line" + (p.withdrawn ? " voided" : ""));
      var h = el("div", "lh");
      h.appendChild(el("strong", null, p.policy.name + " · version " + p.policy.version));
      h.appendChild(el("span", "code", p.code));
      if (p.withdrawn) h.appendChild(el("span", "chip grey", "WITHDRAWN"));
      c.appendChild(h);
      policyList(c, p.lines);
      c.appendChild(el("p", "meta", "Recorded " + when(p.recordedAt) + " · " + (p.policy.currency === "PHP" ? "pesos" : "rupees") + (p.withdrawn ? " · withdrawn: " + p.withdrawn : "")));
      var acts = el("div", "acts");
      var cp = el("button", "btn ghost small", "Start a new version from this"); cp.type = "button";
      cp.addEventListener("click", function () { fillPolicy(p.policy); byId("f-name").focus(); });
      acts.appendChild(cp);
      if (!p.withdrawn && state.chain.ok) acts.appendChild(voidForm(p.seq));
      c.appendChild(acts);
      list.appendChild(c);
    });
  }

  function tierRow(t) {
    var row = el("div", "tier");
    var n = byId("f-tiers").children.length + 1;
    var d = el("input"); d.type = "number"; d.min = 1; d.max = 3650; d.step = 1; d.required = true; d.className = "tdays"; d.placeholder = "e.g. 7";
    d.setAttribute("aria-label", "Step " + n + ": at least this many days before check-in");
    var p = el("input"); p.type = "number"; p.min = 0; p.max = 100; p.step = 1; p.required = true; p.className = "tpct"; p.placeholder = "e.g. 100";
    p.setAttribute("aria-label", "Step " + n + ": refund per cent");
    if (t) { d.value = t.minDays; p.value = t.refundPct; }
    var rm = el("button", "btn ghost small", "Remove"); rm.type = "button";
    rm.addEventListener("click", function () { row.remove(); });
    row.appendChild(el("span", "tl", "Cancel at least")); row.appendChild(d); row.appendChild(el("span", "tl", "days ahead, refund")); row.appendChild(p); row.appendChild(el("span", "tl", "%")); row.appendChild(rm);
    byId("f-tiers").appendChild(row);
  }
  byId("f-addtier").addEventListener("click", function () { tierRow(); });
  tierRow();

  function syncMode() {
    var fixed = byId("f-mode").value === "fixed";
    byId("f-fix-f").hidden = !fixed; byId("f-pct-f").hidden = fixed;
    byId("f-fix").required = fixed; byId("f-pct").required = !fixed;
  }
  byId("f-mode").addEventListener("change", syncMode);

  function fillPolicy(p) {
    byId("f-name").value = p.name; byId("f-cur").value = p.currency; byId("f-mode").value = p.depositMode;
    byId("f-pct").value = p.depositPct || ""; byId("f-fix").value = p.depositFixed ? Math.trunc(p.depositFixed / 100) + "." + String(p.depositFixed % 100).padStart(2, "0") : "";
    byId("f-late").value = p.lateRefundPct; byId("f-ns").value = p.noShowRefundPct; byId("f-extra").value = p.extra || "";
    byId("f-tiers").textContent = ""; (p.tiers || []).forEach(tierRow);
    syncMode();
  }

  byId("pol-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var tiers = [];
    byId("f-tiers").querySelectorAll(".tier").forEach(function (r) {
      tiers.push({ minDays: parseInt(r.querySelector(".tdays").value, 10), refundPct: parseInt(r.querySelector(".tpct").value, 10) });
    });
    var mode = byId("f-mode").value;
    var body = { name: byId("f-name").value, currency: byId("f-cur").value, depositMode: mode, tiers: tiers,
      depositPct: mode === "percent" ? parseInt(byId("f-pct").value, 10) : 0, depositFixed: mode === "fixed" ? byId("f-fix").value : "",
      lateRefundPct: parseInt(byId("f-late").value, 10), noShowRefundPct: parseInt(byId("f-ns").value, 10), extra: byId("f-extra").value };
    post("policy", body, "Policy saved as a new version.").then(function () { byId("pol-form").reset(); byId("f-tiers").textContent = ""; tierRow(); syncMode(); }, function () {});
  });

  // ───── payee ─────
  var payeeFields = { "y-prop": "property", "y-upi": "upiId", "y-upin": "upiName", "y-gc": "gcashNumber", "y-gcn": "gcashName" };
  function renderPayee() {
    Object.keys(payeeFields).forEach(function (id) { if (document.activeElement !== byId(id)) byId(id).value = state.payee[payeeFields[id]] || ""; });
  }
  byId("payee-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var body = {};
    Object.keys(payeeFields).forEach(function (id) { body[payeeFields[id]] = byId(id).value; });
    api("PUT", "api/payee", body).then(function (r) {
      flash("Payee details saved." + (r.keptOld ? " " + r.keptOld + " request(s) already prepared keep the details they were sent with." : ""));
      return load();
    }).catch(function (e) { flash(e.message, "bad"); });
  });

  // ───── new request ─────
  function renderNew() {
    var sel = byId("n-pol"), was = sel.value; sel.textContent = "";
    var live = state.policies.filter(function (p) { return !p.withdrawn; });
    var ph = el("option", null, live.length ? "Choose a policy" : "No policy yet: write one under Policies"); ph.value = ""; sel.appendChild(ph);
    live.forEach(function (p) { var o = el("option", null, p.policy.name + " · v" + p.policy.version + " · " + p.code + " · " + p.policy.currency); o.value = String(p.policy.version); sel.appendChild(o); });
    sel.value = was;
    syncNew();
  }
  function syncNew() {
    var p = null, v = parseInt(byId("n-pol").value, 10);
    state.policies.forEach(function (x) { if (x.policy.version === v) p = x; });
    byId("n-cur").textContent = p ? "in " + (p.policy.currency === "PHP" ? "pesos (₱)" : "rupees (₹)") : "";
    byId("n-preview").textContent = p ? p.lines[0] : "";
    var why = "";
    if (!state.payee.property) why = "Fill in the property name under Payee & property first.";
    else if (p && p.policy.currency === "INR" && !state.payee.upiId) why = "This is a rupee policy: add your UPI ID under Payee & property first.";
    else if (p && p.policy.currency === "PHP" && !state.payee.gcashNumber) why = "This is a peso policy: add your GCash number under Payee & property first.";
    byId("new-blocked").textContent = why; byId("new-blocked").hidden = !why;
  }
  byId("n-pol").addEventListener("change", syncNew);
  byId("n-ci").addEventListener("focus", function () { this.min = today(); });
  byId("new-form").addEventListener("submit", function (ev) {
    ev.preventDefault();
    var body = { policyVersion: parseInt(byId("n-pol").value, 10) || 0, guest: byId("n-guest").value, phone: byId("n-phone").value, checkIn: byId("n-ci").value, total: byId("n-total").value };
    api("POST", "api/booking", body).then(function (e) {
      selected = e.ref; byId("new-form").reset();
      flash("Request " + e.ref + " prepared. Nothing has been sent: open it in WhatsApp or SMS and send it yourself.");
      tab = "bookings"; return load();
    }).catch(function (e) { flash(e.message, "bad"); });
  });

  // ───── register ─────
  function renderRegister() {
    var ok = byId("chain-ok");
    ok.textContent = state.chain.ok ? "Chain check: all " + state.entries.length + " entries hold." : "Chain check FAILS at entry " + state.chain.at + ": " + state.chain.why;
    ok.className = state.chain.ok ? "okline" : "badline";
    var list = byId("reg-list"); list.textContent = "";
    if (!state.entries.length) list.appendChild(el("p", "empty", "The register is empty."));
    state.entries.forEach(function (e) {
      var c = el("div", "line");
      var h = el("div", "lh"); h.appendChild(el("span", "seq", "#" + e.seq)); h.appendChild(el("strong", null, e.kind)); if (e.ref) h.appendChild(el("span", "code", e.ref));
      c.appendChild(h);
      var what = "";
      if (e.kind === "policy") what = e.policy.name + " version " + e.policy.version;
      else if (e.kind === "booking") what = e.booking.guest + ", check-in " + e.booking.checkIn + ", deposit " + money(e.booking.depositAsked, e.booking.policy.currency) + ", policy " + e.booking.policyCode;
      else if (e.kind === "void") what = "Voids entry " + e.void.target + ": " + e.void.reason;
      else what = describe(e, ((state.bookings.filter(function (v) { return v.booking.ref === e.ref; })[0] || { booking: { policy: { currency: "INR" } } }).booking.policy.currency));
      c.appendChild(el("p", "what", what));
      c.appendChild(el("p", "meta", "Recorded " + when(e.recordedAt) + " · hash " + e.hash.slice(0, 12) + "…"));
      list.appendChild(c);
    });
  }

  syncMode();
  load();
})();
