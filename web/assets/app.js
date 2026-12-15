/* FormworkReturn — the local interface.
 *
 * Every rule lives in the Go package behind /api: the day counting, the FIFO
 * matching, the reconciliation, the rounding, the draft stamp. This file reads
 * the answers and draws them; it works nothing out for itself, so there is no
 * second copy of the arithmetic to drift out of step with the one that is
 * tested.
 *
 * Everything is built with createElement and textContent rather than innerHTML:
 * an item name, a site name or a clause is whatever the dealer typed, and it
 * goes into the page as text and never as markup.
 *
 * Every <option> this file creates is given an explicit value. A placeholder
 * option with no value submits its own label text, and a label like
 * "— pick an item —" arriving as an item code is the kind of bug that reaches
 * a customer's bill. The server validates every selection against the
 * catalogue regardless. */
(function () {
  "use strict";

  /* ---------- small helpers ---------- */

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }

  function clear(node) {
    while (node.firstChild) node.removeChild(node.firstChild);
  }

  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message;
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }

  function query(params) {
    var parts = [];
    Object.keys(params).forEach(function (key) {
      var value = params[key];
      if (value === undefined || value === null || value === "") return;
      parts.push(encodeURIComponent(key) + "=" + encodeURIComponent(value));
    });
    return parts.length ? "?" + parts.join("&") : "";
  }

  function api(method, path, body) {
    var options = { method: method, headers: {} };
    if (body !== undefined) {
      options.headers["Content-Type"] = "application/json";
      options.body = JSON.stringify(body);
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.text();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  // fillSelect always sets an explicit value, including on a placeholder.
  function fillSelect(select, options, keep) {
    if (!select) return;
    var previous = keep ? select.value : null;
    clear(select);
    options.forEach(function (option) {
      var node = document.createElement("option");
      node.value = option[0];
      node.textContent = option[1];
      select.appendChild(node);
    });
    if (previous !== null) {
      for (var i = 0; i < select.options.length; i++) {
        if (select.options[i].value === previous) { select.value = previous; return; }
      }
    }
  }

  /* ---------- state the page keeps ---------- */

  var state = null;     // the last /api/state payload
  var photos = [];      // photo IDs attached to the entry being written
  var lastBill = null;

  function money(minor) {
    if (minor === undefined || minor === null) return "";
    var symbol = state && state.currency ? state.currency.symbol : "";
    var neg = minor < 0;
    var v = Math.abs(minor);
    var major = Math.floor(v / 100);
    var frac = v % 100;
    var grouped = String(major).replace(/\B(?=(\d{3})+(?!\d))/g, ",");
    return (neg ? "-" : "") + symbol + grouped + "." + (frac < 10 ? "0" + frac : frac);
  }

  function currentSite() {
    var select = byId("site");
    return select ? select.value : "";
  }

  function asOf() { return byId("asof").value || undefined; }

  function itemName(code) {
    if (!state) return code;
    for (var i = 0; i < state.items.length; i++) {
      if (state.items[i].code === code) return state.items[i].name;
    }
    return code;
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));

  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      var panel = byId("panel-" + button.getAttribute("data-tab"));
      if (panel) panel.hidden = !on;
    });
    flash("");
    if (name === "register") drawLedger();
    if (name === "out") loadBoard().catch(fail);
  }

  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- out now ---------- */

  function termChip(row) {
    if (!row.shortageSet) {
      return el("span", "chip none", "no agreed term");
    }
    return el("span", "chip amber", money(row.shortageRateMinor) + " / unit");
  }

  function loadBoard() {
    var params = { asOf: asOf(), site: currentSite() };
    return Promise.all([
      api("GET", "api/outstanding" + query(params)),
      api("GET", "api/stock" + query({ asOf: asOf() }))
    ]).then(function (both) {
      drawBoard(both[0]);
      drawStock(both[1]);
    });
  }

  function drawBoard(board) {
    var body = byId("out-table").querySelector("tbody");
    clear(body);

    var counts = byId("out-counts");
    clear(counts);
    var sites = {}, oldest = null, hire = 0;
    board.rows.forEach(function (row) {
      sites[row.siteCode] = true;
      hire += row.hireMinor;
      if (oldest === null || row.daysOut > oldest) oldest = row.daysOut;
    });
    [["red", board.totalUnits, "units still out"],
     ["amber", Object.keys(sites).length, "sites holding them"],
     ["amber", oldest === null ? "—" : oldest, "days, the longest"],
     ["green", money(hire), "hire accrued so far"]
    ].forEach(function (c) {
      var box = el("div", "c " + c[0]);
      box.appendChild(el("div", "n", c[1]));
      box.appendChild(el("div", "l", c[2]));
      counts.appendChild(box);
    });

    board.rows.forEach(function (row) {
      var tr = el("tr", "still-out");
      var item = el("td");
      item.appendChild(el("strong", null, row.itemName || row.itemCode));
      item.appendChild(el("span", "basis", row.itemCode));
      tr.appendChild(item);
      tr.appendChild(el("td", null, row.siteName || row.siteCode));
      tr.appendChild(el("td", "num", row.qty + " " + (row.unit || "")));
      var since = el("td", "mono", row.issuedOn);
      if (row.viaTransfer) since.appendChild(el("span", "basis", "arrived by transfer"));
      tr.appendChild(since);
      tr.appendChild(el("td", "num", row.daysOut));
      var charged = el("td", "num", row.daysCharged);
      if (row.viaTransfer) charged.appendChild(el("span", "basis", "at this site since " + row.spellFrom));
      tr.appendChild(charged);
      tr.appendChild(el("td", "num", money(row.hireMinor)));
      var term = el("td");
      term.appendChild(termChip(row));
      if (row.shortageSet) term.appendChild(el("span", "basis", row.shortageClause));
      tr.appendChild(term);
      tr.appendChild(el("td", "mono", row.challan || ""));
      body.appendChild(tr);
    });

    var empty = byId("out-empty");
    empty.hidden = board.rows.length > 0;
    if (board.rows.length === 0) {
      empty.textContent = board.entries === 0
        ? "Nothing has been issued yet, so nothing can be outstanding. This is not a finding that everything is back in the yard — add your items and sites under Catalogue, then record what went out."
        : "Every issue on the register has a return against it as of " + board.asOf + ". That is what the " + board.entries + " entries say; it is only as right as what was entered.";
    }
    byId("conv-line").textContent = "Day counting: " + (state ? state.conventionSentence : "") + ". Returns matched " + (state ? state.returnMatching : "") + ".";
  }

  function drawStock(stock) {
    var body = byId("stock-table").querySelector("tbody");
    clear(body);
    stock.rows.forEach(function (row) {
      var tr = el("tr");
      var name = el("td");
      name.appendChild(el("strong", null, row.name || row.itemCode));
      name.appendChild(el("span", "basis", row.itemCode));
      tr.appendChild(name);
      tr.appendChild(el("td", "num", row.ownedRecorded ? row.owned : "not recorded"));
      tr.appendChild(el("td", "num", row.out));
      tr.appendChild(el("td", "num", row.damaged));
      var serviceable = el("td", "num");
      if (!row.serviceableKnown) {
        serviceable.appendChild(el("span", "chip none", "unknown — no owned quantity"));
      } else if (row.overIssued) {
        serviceable.appendChild(el("span", "chip red", row.serviceable + " — more is out than you own"));
      } else {
        serviceable.textContent = row.serviceable;
      }
      tr.appendChild(serviceable);
      body.appendChild(tr);
    });
    byId("stock-note").textContent = stock.note;
  }

  /* ---------- record a movement ---------- */

  function kindOf() { return byId("m-kind").value; }

  function syncRecordForm() {
    var kind = kindOf();
    byId("m-tosite-field").hidden = kind !== "transfer";
    byId("m-damaged-field").hidden = kind !== "return";
    byId("m-rate-field").hidden = kind !== "issue";
    byId("m-rateunit-row").hidden = kind !== "issue";
    byId("m-photos-block").hidden = kind === "cancel";
    byId("m-what").hidden = kind === "cancel";
    byId("m-qtys").hidden = kind === "cancel";
    byId("m-site-label").textContent = kind === "transfer" ? "Moving from" : "Site";
    byId("m-qty-label").textContent = kind === "return" ? "Quantity back, serviceable" : "Quantity";

    var help = {
      issue: "The hire rate and both penalty terms are frozen onto this entry as they stand today. Changing the catalogue later will not reprice it.",
      "return": "Serviceable and damaged together cannot exceed what is outstanding at this site on this date — a return bigger than what is out is refused, not absorbed. Damaged material clears the outstanding balance and is counted out of serviceable stock for good.",
      transfer: "The lots keep their original issue date and rate: a transfer moves material, it does not restart the hire. The transfer day itself is charged once, at the destination.",
      cancel: "A cancellation supersedes an entry with nothing — for one entered twice, or against the wrong site. The original stays in the file, struck through, with your reason beside it."
    };
    byId("m-help").textContent = help[kind] || "";
  }

  byId("m-kind").addEventListener("change", syncRecordForm);

  byId("m-photo-file").addEventListener("change", function (event) {
    var files = Array.prototype.slice.call(event.target.files || []);
    event.target.value = "";
    if (!files.length) return;
    files.reduce(function (chain, file) {
      return chain.then(function () {
        return fetch("api/photo", { method: "POST", body: file }).then(function (response) {
          return response.json().then(function (payload) {
            if (!response.ok) throw new Error(payload.error || ("the tool returned " + response.status));
            photos.push(payload.id);
          });
        });
      });
    }, Promise.resolve()).then(drawThumbs).catch(fail);
  });

  function drawThumbs() {
    var host = byId("m-thumbs");
    clear(host);
    photos.forEach(function (id) {
      var link = el("a");
      link.href = "api/photo/" + id;
      link.target = "_blank";
      link.rel = "noopener";
      var img = document.createElement("img");
      img.src = "api/photo/" + id;
      img.alt = "Photograph taken at issue";
      link.appendChild(img);
      host.appendChild(link);
    });
    byId("m-photo-count").textContent = photos.length
      ? photos.length + (photos.length === 1 ? " photograph attached" : " photographs attached")
      : "None attached yet.";
  }

  function clearRecordForm() {
    byId("m-qty").value = "0";
    byId("m-damaged").value = "0";
    byId("m-rate").value = "";
    byId("m-rateunit").value = "";
    byId("m-challan").value = "";
    byId("m-note").value = "";
    byId("m-reason").value = "";
    byId("m-supersedes").value = "";
    photos = [];
    drawThumbs();
  }

  byId("m-clear").addEventListener("click", function () { clearRecordForm(); flash(""); });

  byId("m-save").addEventListener("click", function () {
    var kind = kindOf();
    var body = {
      kind: kind,
      onDate: byId("m-date").value,
      itemCode: byId("m-item").value,
      siteCode: byId("m-site").value,
      toSite: kind === "transfer" ? byId("m-tosite").value : "",
      qty: Number(byId("m-qty").value || 0),
      damagedQty: kind === "return" ? Number(byId("m-damaged").value || 0) : 0,
      challan: byId("m-challan").value,
      note: byId("m-note").value,
      photos: photos.slice(),
      supersedes: byId("m-supersedes").value,
      reason: byId("m-reason").value
    };
    if (kind === "cancel") {
      body.itemCode = ""; body.siteCode = ""; body.qty = 0; body.photos = [];
    }
    if (kind === "issue") {
      var typed = byId("m-rate").value.trim();
      if (typed !== "") {
        var parsed = Number(typed.replace(/[, ]/g, ""));
        if (!isFinite(parsed) || parsed < 0) { fail(new Error("\"" + typed + "\" is not a rate")); return; }
        body.rateMinor = Math.round(parsed * 100);
      }
      var unit = byId("m-rateunit").value;
      if (unit !== "") body.rateUnit = unit;
    }
    api("POST", "api/movement", body).then(function (saved) {
      flash("Appended as entry " + saved.id + ". The register is append-only: this entry can be superseded by a correction but never changed.", "ok");
      clearRecordForm();
      return refresh();
    }).catch(fail);
  });

  /* ---------- the register ---------- */

  function drawLedger() {
    if (!state) return;
    var body = byId("ledger-table").querySelector("tbody");
    clear(body);
    var rows = state.movements.slice().reverse();
    rows.forEach(function (m) {
      var replacedBy = state.superseded[m.id];
      var tr = el("tr", replacedBy ? "superseded" : null);
      tr.appendChild(el("td", "mono", m.id));
      tr.appendChild(el("td", null, m.kind));

      var happened = el("td", "mono", m.onDate || "—");
      tr.appendChild(happened);

      var recorded = el("td", "mono");
      if (m.recordedAt) {
        recorded.textContent = m.recordedAt.slice(0, 10);
        var gap = daysBetween(m.onDate, m.recordedAt.slice(0, 10));
        if (gap > 0) recorded.appendChild(el("span", "basis", gap + (gap === 1 ? " day later" : " days later")));
      }
      tr.appendChild(recorded);

      tr.appendChild(el("td", null, m.itemCode ? itemName(m.itemCode) : ""));
      var site = el("td", null, m.siteCode || "");
      if (m.toSite) site.appendChild(el("span", "basis", "→ " + m.toSite));
      tr.appendChild(site);
      tr.appendChild(el("td", "num", m.kind === "cancel" ? "" : m.qty));
      tr.appendChild(el("td", "num", m.damagedQty ? m.damagedQty : ""));
      tr.appendChild(el("td", "mono", m.challan || ""));

      var pics = el("td");
      (m.photos || []).forEach(function (id) {
        var link = el("a", null, "photo");
        link.href = "api/photo/" + id;
        link.target = "_blank";
        link.rel = "noopener";
        link.className = "chip";
        pics.appendChild(link);
      });
      tr.appendChild(pics);

      var why = el("td", "why");
      if (m.supersedes) why.appendChild(el("span", "chip amber", "replaces " + m.supersedes));
      if (replacedBy) why.appendChild(el("span", "chip red", "replaced by " + replacedBy));
      if (m.reason) why.appendChild(el("span", "basis", m.reason));
      if (m.note) why.appendChild(el("span", "basis", m.note));
      tr.appendChild(why);

      body.appendChild(tr);
    });
    byId("ledger-empty").hidden = rows.length > 0;
  }

  function daysBetween(a, b) {
    if (!a || !b) return 0;
    var from = Date.parse(a + "T00:00:00Z"), to = Date.parse(b + "T00:00:00Z");
    if (isNaN(from) || isNaN(to)) return 0;
    return Math.round((to - from) / 86400000);
  }

  /* ---------- the bill ---------- */

  function billParams() {
    return {
      site: currentSite(),
      from: byId("b-from").value,
      to: byId("b-to").value,
      asOf: asOf(),
      claimShortage: byId("b-claim").value
    };
  }

  function runBill() {
    return api("GET", "api/bill" + query(billParams())).then(function (inv) {
      lastBill = inv;
      byId("b-csv").href = "api/bill.csv" + query(billParams());
      drawBill(inv);
    });
  }

  byId("b-run").addEventListener("click", function () { runBill().catch(fail); });

  function drawBill(inv) {
    var host = byId("bill-out");
    clear(host);
    var box = el("div", "bill");

    box.appendChild(el("div", "stamp" + (inv.draft ? "" : " ok"), inv.draft ? "DRAFT" : "READY TO ISSUE"));
    box.appendChild(el("h3", null, "Hire bill — " + (inv.siteName || inv.siteCode || "every site")));

    var meta = el("p", "meta");
    meta.appendChild(el("span", null, "Window " + inv.from + " to " + inv.to + ", register read as of " + inv.asOf));
    if (inv.contractor) meta.appendChild(el("span", null, "Contractor: " + inv.contractor));
    if (inv.dealer && inv.dealer.name) {
      meta.appendChild(el("span", null, "From: " + inv.dealer.name + (inv.dealer.taxId ? " · " + inv.dealer.taxId : "")));
    }
    meta.appendChild(el("span", null, "Day counting: " + inv.conventionSentence));
    meta.appendChild(el("span", null, "Returns matched " + inv.returnMatching));
    meta.appendChild(el("span", null, inv.roundingNote));
    box.appendChild(meta);

    if (inv.draftReasons.length) {
      var blockers = el("div", "blockers");
      blockers.appendChild(el("p", null, inv.draft
        ? "This is a working draft and is not a tax invoice. Before you issue it:"
        : "Notes:"));
      inv.draftReasons.forEach(function (reason) { blockers.appendChild(el("p", null, "• " + reason)); });
      box.appendChild(blockers);
    }

    if (inv.hireLines.length) {
      var wrap = el("div", "tablewrap");
      var table = el("table", "breakdown");
      var head = el("thead");
      var hr = el("tr");
      ["Item", "Site", "Challan", "Out since", "Status", "Charged from", "to", "Days", "Qty", "Rate", "Amount"]
        .forEach(function (h, i) { hr.appendChild(el("th", i >= 7 ? "num" : null, h)); });
      head.appendChild(hr);
      table.appendChild(head);
      var body = el("tbody");
      inv.hireLines.forEach(function (line) {
        var c = line.charge;
        var tr = el("tr", line.status === "STILL OUT" ? "still-out" : null);
        tr.appendChild(el("td", null, line.itemName || line.itemCode));
        tr.appendChild(el("td", null, line.siteName || line.siteCode));
        tr.appendChild(el("td", "mono", line.challan || ""));
        tr.appendChild(el("td", "mono", line.issuedOn));
        tr.appendChild(el("td", null, line.status));
        tr.appendChild(el("td", "mono", c.chargeFrom));
        tr.appendChild(el("td", "mono", c.chargeTo));
        var days = el("td", "num", c.days);
        if (c.floorDays > 0) days.appendChild(el("span", "basis", "incl. " + c.floorDays + " minimum"));
        tr.appendChild(days);
        tr.appendChild(el("td", "num", line.charge.qty));
        tr.appendChild(el("td", "num", money(c.rateMinor) + " / " + c.rateUnit));
        var amount = el("td", "num", money(c.amountMinor));
        amount.appendChild(el("span", "basis", c.basis));
        tr.appendChild(amount);
        body.appendChild(tr);
      });
      table.appendChild(body);
      wrap.appendChild(table);
      box.appendChild(wrap);
    } else {
      box.appendChild(el("p", "empty", "No hire line falls in this window."));
    }

    if (inv.penalties.length) {
      box.appendChild(el("h3", "sub", "Penalties under your own hire agreement"));
      var pwrap = el("div", "tablewrap");
      var ptable = el("table", "breakdown");
      var phead = el("thead");
      var phr = el("tr");
      ["What for", "Item", "Site", "Qty", "Rate", "Amount"].forEach(function (h, i) {
        phr.appendChild(el("th", i >= 3 ? "num" : null, h));
      });
      phead.appendChild(phr);
      ptable.appendChild(phead);
      var pbody = el("tbody");
      inv.penalties.forEach(function (p) {
        var tr = el("tr");
        tr.appendChild(el("td", null, p.reason));
        tr.appendChild(el("td", null, p.itemName || p.itemCode));
        tr.appendChild(el("td", null, p.siteName || p.siteCode));
        tr.appendChild(el("td", "num", p.qty + " " + (p.unit || "")));
        tr.appendChild(el("td", "num", p.priced ? money(p.rateMinor) : "—"));
        var amount = el("td", "num");
        if (p.priced) {
          amount.textContent = money(p.amountMinor);
        } else {
          amount.appendChild(el("span", "notpriced", "NOT PRICED"));
        }
        amount.appendChild(el("span", "basis", p.basis));
        tr.appendChild(amount);
        pbody.appendChild(tr);
      });
      ptable.appendChild(pbody);
      pwrap.appendChild(ptable);
      box.appendChild(pwrap);
    }

    var totals = el("div", "totals");
    var ttable = el("table");
    var tbody = el("tbody");
    function totalRow(label, value, cls) {
      var tr = el("tr", cls);
      tr.appendChild(el("td", null, label));
      tr.appendChild(el("td", "num", value));
      tbody.appendChild(tr);
    }
    totalRow("Hire", money(inv.hireMinor));
    totalRow("Penalties", money(inv.penaltyMinor));
    if (inv.unpriced > 0) totalRow("Penalties not priced", inv.unpriced + " line" + (inv.unpriced === 1 ? "" : "s") + " — not in the total");
    totalRow("Subtotal", money(inv.subtotalMinor));
    totalRow((inv.tax.label || "Tax") + " " + percent(inv.tax.rateBasisPoints) + "% ("
      + (inv.tax.code || "no code entered — check current rules") + ")", money(inv.taxMinor));
    totalRow("Total", money(inv.totalMinor), "grand");
    if (inv.stillOut > 0) totalRow("Still out, no return recorded", inv.stillOut + " units");
    ttable.appendChild(tbody);
    totals.appendChild(ttable);
    box.appendChild(totals);

    if (inv.tax.source) box.appendChild(el("p", "basis", "Tax figures: " + inv.tax.source));

    var notes = el("div", "billnotes");
    inv.notes.forEach(function (note) { notes.appendChild(el("p", null, note)); });
    box.appendChild(notes);

    host.appendChild(box);
  }

  function percent(bp) {
    if (!bp) return "0";
    var whole = Math.floor(bp / 100), frac = bp % 100;
    if (frac === 0) return String(whole);
    if (frac % 10 === 0) return whole + "." + (frac / 10);
    return whole + "." + (frac < 10 ? "0" + frac : frac);
  }

  /* ---------- day counting ---------- */

  byId("c-save").addEventListener("click", function () {
    api("PUT", "api/settings", {
      convention: {
        chargeIssueDay: byId("c-issueday").value === "true",
        chargeReturnDay: byId("c-returnday").value === "true",
        minimumDays: Number(byId("c-minimum").value || 0),
        monthBasis: byId("c-monthbasis").value
      }
    }).then(function (fresh) {
      state = fresh;
      drawSettings();
      flash("Saved. Every bill from now on prints this convention and counts by it.", "ok");
      return loadBoard();
    }).catch(fail);
  });

  byId("d-run").addEventListener("click", function () { runDays().catch(fail); });

  function runDays() {
    return api("GET", "api/days" + query({
      issuedOn: byId("d-issued").value,
      returnedOn: byId("d-returned").value,
      qty: byId("d-qty").value,
      rate: byId("d-rate").value,
      rateUnit: byId("d-rateunit").value,
      asOf: asOf()
    })).then(function (answer) {
      var host = byId("days-out");
      clear(host);
      var c = answer.charge;
      var box = el("div", "derive");
      var big = el("div", "big", c.days);
      big.appendChild(el("small", null, c.days === 1 ? " day charged" : " days charged"));
      box.appendChild(big);
      box.appendChild(el("div", "big", money(c.amountMinor)));

      var dl = el("dl");
      function pair(k, v) { dl.appendChild(el("dt", null, k)); dl.appendChild(el("dd", null, v)); }
      pair("First charged day", c.chargeFrom || "—");
      pair("Last charged day", c.chargeTo || "—");
      pair("Days the hire actually ran", c.spanDays);
      if (c.floorDays > 0) pair("Added by the minimum hire", c.floorDays);
      if (c.wholeMonths) pair("Whole calendar months", c.wholeMonths);
      if (c.residualDays) pair("Days beyond them", c.residualDays);
      pair("Still out?", answer.stillOut ? "yes — charged to the as-of date" : "no");
      box.appendChild(dl);

      box.appendChild(el("p", "sentence", c.basis));
      box.appendChild(el("p", "sentence", answer.conventionSentence));
      host.appendChild(box);
    });
  }

  Array.prototype.slice.call(document.querySelectorAll("[data-boundary]")).forEach(function (button) {
    button.addEventListener("click", function () {
      var cases = {
        "same-day": ["2026-03-02", "2026-03-02"],
        "next-day": ["2026-03-02", "2026-03-03"],
        "month-end": ["2026-01-25", "2026-02-05"],
        "leap": ["2028-02-28", "2028-03-01"],
        "leap-month": ["2028-02-01", "2028-03-01"]
      };
      var pick = cases[button.getAttribute("data-boundary")];
      byId("d-issued").value = pick[0];
      byId("d-returned").value = pick[1];
      runDays().catch(fail);
    });
  });

  /* ---------- catalogue ---------- */

  function rateFromField(id) {
    var raw = byId(id).value.trim();
    if (raw === "") return 0;
    var parsed = Number(raw.replace(/[, ]/g, ""));
    if (!isFinite(parsed) || parsed < 0) throw new Error("\"" + raw + "\" is not an amount");
    return Math.round(parsed * 100);
  }

  byId("i-save").addEventListener("click", function () {
    var body;
    try {
      body = {
        code: byId("i-code").value,
        name: byId("i-name").value,
        unit: byId("i-unit").value,
        rateMinor: rateFromField("i-rate"),
        rateUnit: byId("i-rateunit").value,
        ownedQty: Number(byId("i-owned").value || 0),
        shortage: { rateMinor: rateFromField("i-shortrate"), clause: byId("i-shortclause").value },
        damage: { rateMinor: rateFromField("i-damrate"), clause: byId("i-damclause").value },
        note: ""
      };
    } catch (err) { fail(err); return; }
    api("PUT", "api/item", body).then(function () {
      flash("Saved. Issues already on the register keep the rate they went out at.", "ok");
      clearItemForm();
      return refresh();
    }).catch(fail);
  });

  function clearItemForm() {
    ["i-code", "i-name", "i-unit", "i-rate", "i-owned", "i-shortrate", "i-shortclause", "i-damrate", "i-damclause"]
      .forEach(function (id) { byId(id).value = ""; });
    byId("i-rateunit").value = "day";
  }

  byId("i-clear").addEventListener("click", function () { clearItemForm(); flash(""); });

  function loadItemIntoForm(item) {
    byId("i-code").value = item.code;
    byId("i-name").value = item.name;
    byId("i-unit").value = item.unit;
    byId("i-rate").value = (item.rateMinor / 100).toFixed(2);
    byId("i-rateunit").value = item.rateUnit;
    byId("i-owned").value = item.ownedQty || "";
    byId("i-shortrate").value = item.shortage.rateMinor ? (item.shortage.rateMinor / 100).toFixed(2) : "";
    byId("i-shortclause").value = item.shortage.clause || "";
    byId("i-damrate").value = item.damage.rateMinor ? (item.damage.rateMinor / 100).toFixed(2) : "";
    byId("i-damclause").value = item.damage.clause || "";
    flash("Editing " + item.code + ". Saving replaces the catalogue entry; it does not reprice anything already issued.");
  }

  byId("s-save").addEventListener("click", function () {
    api("PUT", "api/site", {
      code: byId("s-code").value,
      name: byId("s-name").value,
      contractor: byId("s-contractor").value,
      note: ""
    }).then(function () {
      flash("Saved.", "ok");
      byId("s-code").value = ""; byId("s-name").value = ""; byId("s-contractor").value = "";
      return refresh();
    }).catch(fail);
  });

  function termCell(term) {
    var td = el("td");
    if (!term.rateMinor || !term.clause) {
      td.appendChild(el("span", "chip none", "none agreed"));
      return td;
    }
    td.appendChild(el("span", "chip amber", money(term.rateMinor) + " / unit"));
    td.appendChild(el("span", "basis", term.clause));
    return td;
  }

  function drawCatalogue() {
    var body = byId("items-table").querySelector("tbody");
    clear(body);
    state.items.forEach(function (item) {
      var tr = el("tr");
      tr.appendChild(el("td", "mono", item.code));
      tr.appendChild(el("td", null, item.name));
      tr.appendChild(el("td", "num", money(item.rateMinor) + " / " + item.rateUnit));
      tr.appendChild(termCell(item.shortage));
      tr.appendChild(termCell(item.damage));
      tr.appendChild(el("td", "num", item.ownedQty || "—"));
      var actions = el("td");
      var edit = el("button", "btn ghost rowdel", "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { loadItemIntoForm(item); });
      actions.appendChild(edit);
      var drop = el("button", "btn ghost rowdel", "Remove");
      drop.type = "button";
      drop.addEventListener("click", function () {
        api("DELETE", "api/item" + query({ code: item.code }))
          .then(function () { flash("Removed from the catalogue.", "ok"); return refresh(); })
          .catch(fail);
      });
      actions.appendChild(drop);
      tr.appendChild(actions);
      body.appendChild(tr);
    });

    var sbody = byId("sites-table").querySelector("tbody");
    clear(sbody);
    state.sites.forEach(function (site) {
      var tr = el("tr");
      tr.appendChild(el("td", "mono", site.code));
      tr.appendChild(el("td", null, site.name));
      tr.appendChild(el("td", null, site.contractor || ""));
      var actions = el("td");
      var drop = el("button", "btn ghost rowdel", "Remove");
      drop.type = "button";
      drop.addEventListener("click", function () {
        api("DELETE", "api/site" + query({ code: site.code }))
          .then(function () { flash("Removed from the catalogue.", "ok"); return refresh(); })
          .catch(fail);
      });
      actions.appendChild(drop);
      tr.appendChild(actions);
      sbody.appendChild(tr);
    });
  }

  /* ---------- settings ---------- */

  byId("t-save").addEventListener("click", function () {
    var rate = byId("x-rate").value.trim();
    var bp = 0;
    if (rate !== "") {
      var parsed = Number(rate.replace(/[, %]/g, ""));
      if (!isFinite(parsed) || parsed < 0) { fail(new Error("\"" + rate + "\" is not a percentage")); return; }
      bp = Math.round(parsed * 100);
    }
    api("PUT", "api/settings", {
      dealer: {
        name: byId("t-name").value, address: byId("t-address").value,
        taxId: byId("t-taxid").value, phone: byId("t-phone").value
      },
      currency: byId("t-currency").value,
      tax: {
        label: byId("x-label").value || "Tax",
        code: byId("x-code").value,
        rateBasisPoints: bp,
        source: byId("x-source").value,
        confirmed: byId("x-confirmed").checked
      }
    }).then(function (fresh) {
      state = fresh;
      drawSettings();
      flash("Saved.", "ok");
    }).catch(fail);
  });

  function drawSettings() {
    byId("data-file").textContent = state.dataFile;
    byId("data-file-2").textContent = state.dataFile;
    byId("photo-dir").textContent = state.photoDir;
    byId("photo-dir-2").textContent = state.photoDir;

    byId("c-issueday").value = state.convention.chargeIssueDay ? "true" : "false";
    byId("c-returnday").value = state.convention.chargeReturnDay ? "true" : "false";
    byId("c-minimum").value = state.convention.minimumDays;
    byId("c-monthbasis").value = state.convention.monthBasis;
    byId("c-sentence").textContent = "Your convention: " + state.conventionSentence + ". Returns matched " + state.returnMatching + ".";

    byId("t-name").value = state.dealer.name || "";
    byId("t-address").value = state.dealer.address || "";
    byId("t-taxid").value = state.dealer.taxId || "";
    byId("t-phone").value = state.dealer.phone || "";
    byId("x-label").value = state.tax.label || "";
    byId("x-code").value = state.tax.code || "";
    byId("x-rate").value = state.tax.rateBasisPoints ? percent(state.tax.rateBasisPoints) : "";
    byId("x-source").value = state.tax.source || "";
    byId("x-confirmed").checked = !!state.tax.confirmed;

    var symbol = state.currency.symbol;
    Array.prototype.slice.call(document.querySelectorAll(".i-symbol")).forEach(function (node) { node.textContent = symbol; });
    byId("m-rate-symbol").textContent = symbol;
    byId("d-rate-symbol").textContent = symbol;

    var host = byId("tax-blockers");
    clear(host);
    if (state.taxBlockers.length) {
      var box = el("div", "blockers");
      box.appendChild(el("p", null, "Every bill is stamped DRAFT while any of these stands:"));
      state.taxBlockers.forEach(function (reason) { box.appendChild(el("p", null, "• " + reason)); });
      host.appendChild(box);
    } else {
      var ok = el("div", "stamp ok", "TAX FIGURES CONFIRMED BY YOU");
      host.appendChild(ok);
      host.appendChild(el("p", "basis", "This tool has not checked them and cannot: it records that you did, and prints the source you gave on every bill."));
    }
  }

  /* ---------- wiring ---------- */

  function drawSelects() {
    var sites = state.sites.map(function (site) { return [site.code, site.code + " — " + site.name]; });
    fillSelect(byId("site"), [["", "Every site"]].concat(sites), true);
    fillSelect(byId("m-site"), [["", "— pick a site —"]].concat(sites), true);
    fillSelect(byId("m-tosite"), [["", "— pick a site —"]].concat(sites), true);

    var items = state.items.map(function (item) { return [item.code, item.code + " — " + item.name]; });
    fillSelect(byId("m-item"), [["", "— pick an item —"]].concat(items), true);

    var corrigible = [["", "— not a correction —"]];
    state.movements.forEach(function (m) {
      if (state.superseded[m.id]) return;
      if (m.kind === "cancel") return;
      corrigible.push([m.id, m.id + " · " + m.kind + " · " + (m.onDate || "") + " · " + (m.itemCode || "") + " · " + (m.siteCode || "") + " · qty " + m.qty]);
    });
    fillSelect(byId("m-supersedes"), corrigible, true);

    fillSelect(byId("t-currency"), state.currencies.map(function (c) {
      return [c.code, c.code + " — " + c.symbol + ", " + c.minor];
    }), true);
    byId("t-currency").value = state.currency.code;
  }

  function refresh() {
    return api("GET", "api/state" + query({ asOf: asOf() })).then(function (fresh) {
      state = fresh;
      byId("trouble").hidden = !fresh.trouble;
      byId("trouble").textContent = fresh.trouble
        ? "This register does not reconcile, so no balance below can be trusted: " + fresh.trouble
        : "";
      drawSelects();
      drawSettings();
      drawCatalogue();
      drawLedger();
      syncRecordForm();
      return loadBoard();
    });
  }

  byId("site").addEventListener("change", function () { loadBoard().catch(fail); });
  byId("asof").addEventListener("change", function () { refresh().catch(fail); });

  api("GET", "api/state")
    .then(function (fresh) {
      state = fresh;
      byId("asof").value = fresh.today;
      byId("m-date").value = fresh.today;
      byId("d-issued").value = fresh.today;
      byId("b-to").value = fresh.today;
      byId("b-from").value = fresh.today.slice(0, 8) + "01";
      byId("i-rateunit").value = "day";
      drawThumbs();
      byId("b-csv").href = "api/bill.csv" + query(billParams());
      return refresh();
    })
    .catch(function (err) {
      flash("The tool could not be reached: " + (err.message || err), "bad");
    });
})();
