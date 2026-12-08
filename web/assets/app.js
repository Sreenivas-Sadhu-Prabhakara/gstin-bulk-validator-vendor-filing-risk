/* GSTIN filing-risk check — the local interface.
 *
 * Every rule lives in the Go packages behind /api: the checksum, the overdue
 * periods, the scoring. This file draws the answers and works nothing out
 * for itself, so there is no second copy of a rule to drift.
 *
 * Everything is built with createElement and textContent, never innerHTML:
 * a vendor name or note is whatever someone typed, and goes in as text. */
(function () {
  "use strict";

  function el(tag, className, text) {
    var node = document.createElement(tag);
    if (className) node.className = className;
    if (text !== undefined && text !== null) node.textContent = String(text);
    return node;
  }
  function clear(node) { while (node.firstChild) node.removeChild(node.firstChild); }
  function byId(id) { return document.getElementById(id); }

  function flash(message, level) {
    var box = byId("flash");
    box.textContent = message || "";
    if (level) box.setAttribute("data-level", level); else box.removeAttribute("data-level");
    box.hidden = !message;
  }
  function fail(err) { flash(err && err.message ? err.message : String(err), "bad"); }

  // Every write carries X-Open-MSME, which the server requires so that a page
  // on another site cannot post to this one.
  function request(method, path, body, raw) {
    var options = { method: method, headers: {} };
    if (method !== "GET") options.headers["X-Open-MSME"] = "1";
    if (body !== undefined) {
      if (raw) { options.headers["Content-Type"] = "text/csv"; options.body = body; }
      else { options.headers["Content-Type"] = "application/json"; options.body = JSON.stringify(body); }
    }
    return fetch(path, options).then(function (response) {
      var type = response.headers.get("Content-Type") || "";
      if (type.indexOf("application/json") < 0) {
        if (!response.ok) throw new Error("the tool returned " + response.status);
        return response.blob();
      }
      return response.json().then(function (payload) {
        if (!response.ok) throw new Error((payload && payload.error) || ("the tool returned " + response.status));
        return payload;
      });
    });
  }

  /* ---------- formatting ---------- */

  function rupees(paise) {
    var p = Math.round(Number(paise) || 0);
    var whole = String(Math.floor(p / 100));
    var frac = String(p % 100).padStart(2, "0");
    if (whole.length > 3) {
      var head = whole.slice(0, -3), tail = whole.slice(-3), parts = [];
      while (head.length > 2) { parts.unshift(head.slice(-2)); head = head.slice(0, -2); }
      if (head) parts.unshift(head);
      whole = parts.join(",") + "," + tail;
    }
    return "₹" + whole + "." + frac;
  }
  function plainRupees(paise) {
    if (!paise) return "";
    return Math.floor(paise / 100) + "." + String(paise % 100).padStart(2, "0");
  }
  var MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
  function periodLabel(key) {
    if (!key) return "—";
    if (key === "never") return "never filed";
    var m = /^(\d{4})-(\d{2})$/.exec(key);
    return m ? MONTHS[Number(m[2]) - 1] + " " + m[1] : key;
  }
  var BAND = { critical: "Critical", high: "High", watch: "Watch", low: "Low", unverified: "Unverified" };
  var STATUS = { "": "not recorded", active: "Active", cancelled: "Cancelled", suspended: "Suspended", inactive: "Inactive", provisional: "Provisional" };

  /* percent typed as "18" or "18.5" → basis points, without floating point */
  function pctToBps(text) {
    var m = /^\s*(\d{1,2})(?:\.(\d{1,2}))?\s*$/.exec(text);
    if (!m) return null;
    return Number(m[1]) * 100 + Number(((m[2] || "") + "00").slice(0, 2));
  }
  function bpsToPct(bps) {
    return bps % 100 === 0 ? String(bps / 100) : (Math.floor(bps / 100) + "." + String(bps % 100).padStart(2, "0")).replace(/0$/, "");
  }

  /* ---------- tabs ---------- */

  var tabs = Array.prototype.slice.call(document.querySelectorAll("[data-tab]"));
  function show(name) {
    tabs.forEach(function (button) {
      var on = button.getAttribute("data-tab") === name;
      button.setAttribute("aria-pressed", on ? "true" : "false");
      byId("panel-" + button.getAttribute("data-tab")).hidden = !on;
    });
    flash("");
  }
  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- state ---------- */

  var state = null;
  var lastReport = null;

  function load() {
    return request("GET", "api/state").then(function (s) {
      state = s;
      byId("data-file").textContent = s.dataFile;
      if (!byId("asof").value) byId("asof").value = s.today;
      drawExpected(s.expected);
      drawVendors();
      fillSettings(s.settings);
    });
  }

  function drawExpected(e) {
    byId("expected").textContent = "Latest periods now overdue — GSTR-1: " + e.gstr1Monthly + " (monthly), quarter to " +
      e.gstr1Quarterly + " (quarterly). GSTR-3B: " + e.gstr3bMonthly + " (monthly), quarter to " + e.gstr3bQuarterly + " (quarterly).";
  }

  /* ---------- check ---------- */

  function checkBody() { return { list: byId("list").value, asOf: byId("asof").value }; }

  function runCheck() {
    flash("");
    return request("POST", "api/check", checkBody()).then(function (rep) {
      lastReport = rep;
      drawExpected(rep.expected);
      drawReport(rep);
    }).catch(fail);
  }

  function count(parent, cls, n, label) {
    var box = el("div", "c " + cls);
    box.appendChild(el("div", "n", n));
    box.appendChild(el("div", "l", label));
    parent.appendChild(box);
  }

  function lagCell(lag, recorded) {
    var td = el("td");
    if (!recorded) { td.textContent = "—"; return td; }
    if (!lag.recorded) { td.textContent = "not recorded"; td.className = "late"; return td; }
    td.appendChild(el("span", null, lag.last));
    if (lag.never) { td.className = "late"; return td; }
    if (lag.periods > 0) {
      td.className = "late";
      td.appendChild(el("span", "sub2", lag.periods + " behind"));
    } else {
      td.appendChild(el("span", "sub2", "up to date"));
    }
    return td;
  }

  function drawReport(rep) {
    byId("results").hidden = false;
    byId("report-csv").disabled = rep.rows.length === 0;
    var counts = byId("counts");
    clear(counts);
    var c = rep.counts;
    count(counts, "critical", c.critical, "Critical");
    count(counts, "high", c.high, "High");
    count(counts, "watch", c.watch, "Watch");
    count(counts, "low", c.low, "Low");
    count(counts, "unverified", c.unverified, "Unverified");
    count(counts, "money", rupees(c.atRiskPaise), "ITC on critical + high");

    var dups = byId("dups");
    dups.hidden = rep.duplicates.length === 0;
    dups.textContent = rep.duplicates.length ? "Pasted more than once, checked once: " + rep.duplicates.join(", ") : "";

    var body = byId("rank-table").querySelector("tbody");
    clear(body);
    if (rep.rows.length === 0) {
      var tr = el("tr"), td = el("td", "empty", "Nothing to check. Paste some GSTINs, or record vendors under Vendor status.");
      td.colSpan = 10; tr.appendChild(td); body.appendChild(tr);
      return;
    }
    rep.rows.forEach(function (row) {
      var tr = el("tr");
      tr.appendChild(el("td", "num", row.rank));
      var band = el("td"); band.appendChild(el("span", "chip " + row.band, BAND[row.band] || row.band)); tr.appendChild(band);
      var g = el("td", "mono", row.check.gstin || row.check.input);
      if (row.check.valid) g.appendChild(el("span", "sub2", row.check.state + (row.check.entityType ? " · " + row.check.entityType : "")));
      else g.appendChild(el("span", "sub2", "invalid"));
      tr.appendChild(g);
      tr.appendChild(el("td", null, row.vendor.name || ""));
      var status = el("td", null, row.recorded ? STATUS[row.vendor.status] : "not checked");
      if (row.recorded && row.vendor.statusDate) status.appendChild(el("span", "sub2", "from " + row.vendor.statusDate));
      tr.appendChild(status);
      tr.appendChild(lagCell(row.gstr1, row.recorded));
      tr.appendChild(lagCell(row.gstr3b, row.recorded));
      tr.appendChild(el("td", "num", row.vendor.itcPaise ? rupees(row.vendor.itcPaise) : ""));
      tr.appendChild(el("td", "num", row.score));
      var acts = el("td", "acts");
      var why = el("button", null, "Why");
      why.type = "button";
      why.setAttribute("aria-expanded", "false");
      acts.appendChild(why);
      if (row.check.valid) {
        var edit = el("button", null, row.recorded ? "Edit" : "Record");
        edit.type = "button";
        edit.addEventListener("click", function () { editVendor(row.recorded ? row.vendor : { gstin: row.check.gstin }); });
        acts.appendChild(edit);
      }
      tr.appendChild(acts);
      body.appendChild(tr);

      var detail = el("tr", "detail"), dtd = el("td");
      dtd.colSpan = 10;
      dtd.appendChild(el("p", "act", row.action));
      var ul = el("ul");
      row.reasons.forEach(function (r) {
        var li = el("li", null, r.text);
        li.appendChild(el("span", "basis" + (r.basis === "this tool" ? "" : " law"), r.basis));
        ul.appendChild(li);
      });
      dtd.appendChild(ul);
      detail.appendChild(dtd);
      detail.hidden = true;
      body.appendChild(detail);
      why.addEventListener("click", function () {
        detail.hidden = !detail.hidden;
        why.setAttribute("aria-expanded", detail.hidden ? "false" : "true");
      });
    });
  }

  function save(blob, name) {
    var url = URL.createObjectURL(blob);
    var a = el("a");
    a.href = url; a.download = name;
    document.body.appendChild(a); a.click(); a.remove();
    setTimeout(function () { URL.revokeObjectURL(url); }, 1000);
  }

  byId("run").addEventListener("click", runCheck);
  byId("report-csv").addEventListener("click", function () {
    request("POST", "api/report.csv", checkBody()).then(function (blob) {
      save(blob, "vendor-itc-risk-" + (lastReport ? lastReport.asOf : "report") + ".csv");
    }).catch(fail);
  });

  /* ---------- vendors ---------- */

  function drawVendors() {
    var body = byId("vendor-table").querySelector("tbody");
    clear(body);
    byId("vendor-count").textContent = state.vendors.length === 1 ? "1 vendor" : state.vendors.length + " vendors";
    if (state.vendors.length === 0) {
      var tr = el("tr"), td = el("td", "empty", "No vendors recorded yet. Import a status sheet or add one above.");
      td.colSpan = 9; tr.appendChild(td); body.appendChild(tr);
      return;
    }
    state.vendors.forEach(function (v) {
      var tr = el("tr");
      tr.appendChild(el("td", "mono", v.gstin));
      tr.appendChild(el("td", null, v.name));
      tr.appendChild(el("td", null, STATUS[v.status]));
      tr.appendChild(el("td", null, periodLabel(v.lastGstr1)));
      tr.appendChild(el("td", null, periodLabel(v.lastGstr3b)));
      tr.appendChild(el("td", null, v.frequency));
      tr.appendChild(el("td", "num", v.itcPaise ? rupees(v.itcPaise) : ""));
      tr.appendChild(el("td", null, v.checkedOn || "—"));
      var acts = el("td", "acts");
      var edit = el("button", null, "Edit"); edit.type = "button";
      edit.addEventListener("click", function () { editVendor(v); });
      var del = el("button", "danger", "Delete"); del.type = "button";
      del.addEventListener("click", function () {
        if (!window.confirm("Delete the record for " + v.gstin + "?")) return;
        request("DELETE", "api/vendor?gstin=" + encodeURIComponent(v.gstin)).then(function () {
          flash("Deleted " + v.gstin + ".", "ok");
          return load();
        }).catch(fail);
      });
      acts.appendChild(edit); acts.appendChild(del);
      tr.appendChild(acts);
      body.appendChild(tr);
    });
  }

  function editVendor(v) {
    show("vendors");
    byId("v-gstin").value = v.gstin || "";
    byId("v-name").value = v.name || "";
    byId("v-status").value = v.status || "";
    byId("v-statusdate").value = v.statusDate || "";
    byId("v-r1").value = v.lastGstr1 || "";
    byId("v-r3").value = v.lastGstr3b || "";
    byId("v-freq").value = v.frequency || "monthly";
    byId("v-itc").value = plainRupees(v.itcPaise);
    byId("v-checked").value = v.checkedOn || (state ? state.today : "");
    byId("v-note").value = v.note || "";
    byId("form-title").scrollIntoView({ block: "start" });
    byId("v-name").focus();
  }

  byId("vendor-form").addEventListener("submit", function (event) {
    event.preventDefault();
    request("PUT", "api/vendor", {
      gstin: byId("v-gstin").value, name: byId("v-name").value, status: byId("v-status").value,
      statusDate: byId("v-statusdate").value, lastGstr1: byId("v-r1").value, lastGstr3b: byId("v-r3").value,
      frequency: byId("v-freq").value, itc: byId("v-itc").value, checkedOn: byId("v-checked").value, note: byId("v-note").value
    }).then(function (saved) {
      flash("Saved " + saved.gstin + ".", "ok");
      byId("vendor-form").reset();
      return load();
    }).catch(fail);
  });

  byId("import").addEventListener("click", function () {
    var file = byId("csv-file").files[0];
    if (!file) { flash("Choose a CSV file first.", "bad"); return; }
    var mode = byId("csv-mode").value;
    if (mode === "replace" && !window.confirm("Replace every vendor record with this file?")) return;
    file.text().then(function (text) {
      return request("POST", "api/status.csv?mode=" + mode, text, true);
    }).then(function (out) {
      var list = byId("warnings");
      clear(list);
      out.warnings.forEach(function (w) { list.appendChild(el("li", null, w)); });
      list.hidden = out.warnings.length === 0;
      flash("Imported " + out.imported + " row" + (out.imported === 1 ? "" : "s") + "; " + out.vendors + " vendors on record" +
        (out.warnings.length ? ", " + out.warnings.length + " skipped (listed below)." : "."), out.warnings.length ? "" : "ok");
      return load();
    }).catch(fail);
  });

  /* ---------- settings ---------- */

  function fillSettings(s) {
    byId("s-r1m").value = s.gstr1MonthlyDueDay;
    byId("s-r1q").value = s.gstr1QuarterlyDueDay;
    byId("s-r3m").value = s.gstr3bMonthlyDueDay;
    byId("s-r3q").value = s.gstr3bQuarterlyDueDay;
    byId("s-int").value = bpsToPct(s.interestBps);
    byId("s-stale").value = s.staleDays;
  }

  function putSettings(s) {
    return request("PUT", "api/settings", s).then(function (st) {
      state = st;
      fillSettings(st.settings);
      drawExpected(st.expected);
      flash("Saved.", "ok");
    }).catch(fail);
  }

  byId("settings-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var bps = pctToBps(byId("s-int").value);
    if (bps === null) { flash("Interest must be a percentage such as 18 or 18.5.", "bad"); return; }
    putSettings({
      gstr1MonthlyDueDay: Number(byId("s-r1m").value), gstr1QuarterlyDueDay: Number(byId("s-r1q").value),
      gstr3bMonthlyDueDay: Number(byId("s-r3m").value), gstr3bQuarterlyDueDay: Number(byId("s-r3q").value),
      interestBps: bps, staleDays: Number(byId("s-stale").value)
    });
  });
  byId("s-defaults").addEventListener("click", function () { if (state) putSettings(state.defaults); });

  load().catch(fail);
})();
