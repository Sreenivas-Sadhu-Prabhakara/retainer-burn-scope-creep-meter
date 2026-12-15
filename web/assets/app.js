/* Retainer Burn & Scope-Creep Meter — the local interface.
 *
 * Every rule lives in the Go package behind /api. This file reads the answers
 * and draws them; it works nothing out for itself, so there is no second copy
 * of the burn arithmetic, the pro-rating or the creep thresholds to drift out
 * of step with the one that is tested.
 *
 * Money arrives as integer minor units and is formatted here for display only.
 * Nothing in this file does arithmetic on an amount.
 *
 * Everything is built with createElement and textContent rather than
 * innerHTML: a client name or a task description is whatever the owner typed,
 * and it goes into the page as text and never as markup. */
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

  /* ---------- formatting ----------
     The same three formatters the Go side uses, for display only. Minutes and
     basis points arrive as integers and leave as text. */

  function mins(total) {
    var negative = total < 0;
    var v = negative ? -total : total;
    var out;
    if (v >= 60 && v % 60 === 0) out = (v / 60) + "h";
    else if (v >= 60) out = Math.floor(v / 60) + "h " + (v % 60) + "m";
    else out = v + "m";
    return negative ? "-" + out : out;
  }

  /* money takes minor units and splits off the hundredths. No grouping: the
     rupee groups by lakh and the peso by thousand, and the sentences the Go
     side writes carry no separators at all, so one amount would appear two
     ways on the same screen. Plain is the one form that always agrees. */
  function money(minor, symbol) {
    var negative = minor < 0;
    var v = negative ? -minor : minor;
    var cents = String(v % 100);
    if (cents.length < 2) cents = "0" + cents;
    return (negative ? "-" : "") + (symbol || "") + Math.floor(v / 100) + "." + cents;
  }

  function pct(bp) {
    var negative = bp < 0;
    var v = negative ? -bp : bp;
    var tenths = Math.round(v / 10);
    return (negative ? "-" : "") + Math.floor(tenths / 10) + "." + (tenths % 10) + "%";
  }

  /* step rounds a percentage to the nearest five for the bar classes. */
  function step(bp) {
    var p = Math.round(bp / 100);
    if (p < 0) p = 0;
    if (p > 100) p = 100;
    return Math.round(p / 5) * 5;
  }

  function statusClass(status) {
    if (status === "over") return "red";
    if (status === "watch") return "amber";
    if (status === "clear") return "green";
    return "";
  }

  /* ---------- state the page keeps ---------- */

  var state = null;      // the last /api/state payload
  var scopeRows = [];    // the scope-item rows in the retainer form
  var lastOrder = null;

  function retainerFor(client) {
    if (!state) return null;
    var key = String(client || "").trim().toLowerCase();
    for (var i = 0; i < state.retainers.length; i++) {
      if (state.retainers[i].client.trim().toLowerCase() === key) return state.retainers[i];
    }
    return null;
  }

  function symbolFor(client) {
    var r = retainerFor(client);
    if (!r) return "";
    for (var i = 0; i < state.currencies.length; i++) {
      if (state.currencies[i].code === r.currency) return state.currencies[i].symbol;
    }
    return "";
  }

  function period() { return byId("period").value || undefined; }
  function asOf() { return byId("asof").value || undefined; }
  function scope(extra) {
    var params = { period: period(), asOf: asOf() };
    if (extra) Object.keys(extra).forEach(function (k) { params[k] = extra[k]; });
    return params;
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
    if (name === "board") drawBoard();
    if (name === "client") drawClient();
    if (name === "log") drawLog();
    if (name === "order") drawOrder();
    if (name === "clients") drawRetainers();
  }

  tabs.forEach(function (button) {
    button.addEventListener("click", function () { show(button.getAttribute("data-tab")); });
  });

  /* ---------- the burn meter ---------- */

  function meter(burnBP, projectedBP, status, big) {
    var wrap = el("div", "meter" + (big ? " big" : ""));
    var bar = el("div", "bar");
    var fill = el("i", "w" + step(burnBP) + (statusClass(status) ? " " + statusClass(status) : ""));
    bar.appendChild(fill);
    if (projectedBP !== undefined && projectedBP !== null && projectedBP > burnBP) {
      var mark = el("u", "l" + step(projectedBP));
      mark.title = "on pace to finish at " + pct(projectedBP);
      bar.appendChild(mark);
    }
    wrap.appendChild(bar);
    wrap.appendChild(el("span", "pct", pct(burnBP)));
    return wrap;
  }

  /* ---------- all clients ---------- */

  function drawBoard() {
    var exportLink = byId("board-export");
    exportLink.setAttribute("href", "api/board.csv" + query(scope()));

    api("GET", "/api/board" + query(scope())).then(function (data) {
      var body = byId("board-table").querySelector("tbody");
      clear(body);
      byId("board-empty").hidden = data.rows.length > 0;
      byId("board-table").parentNode.hidden = data.rows.length === 0;

      data.rows.forEach(function (row) {
        var tr = el("tr");
        if (row.status === "over") tr.className = "gone";
        else if (row.status === "watch") tr.className = "warn";

        var statusCell = el("td");
        statusCell.appendChild(el("span", "chip " + statusClass(row.status), row.status));
        tr.appendChild(statusCell);

        var nameCell = el("td", "name", row.client);
        if (row.allowance.partial) {
          nameCell.appendChild(el("span", "sub2",
            "part month: " + row.allowance.activeFrom + " to " + row.allowance.activeTo));
        }
        tr.appendChild(nameCell);

        var meterCell = el("td");
        meterCell.appendChild(meter(row.burnBP, row.projectedBP, row.status));
        tr.appendChild(meterCell);

        var symbol = symbolFor(row.client);
        tr.appendChild(el("td", "num mono", mins(row.availableMinutes)));
        tr.appendChild(el("td", "num mono", mins(row.countedMinutes)));

        var left = el("td", "num mono",
          row.overMinutes > 0 ? "-" + mins(row.overMinutes) : mins(row.remainingMinutes));
        tr.appendChild(left);

        var creepCell = el("td", "num mono",
          row.creep.creepMinutes > 0 ? mins(row.creep.creepMinutes) : "—");
        if (row.creep.creepMinutes > 0) {
          creepCell.appendChild(el("span", "sub2", money(row.creep.changeOrderValue, symbol)));
        }
        tr.appendChild(creepCell);

        tr.appendChild(el("td", "mono", row.closed ? "closed" : row.pace));

        var acts = el("td", "acts");
        var open = el("button", null, "Open");
        open.type = "button";
        open.addEventListener("click", function () {
          byId("client").value = row.client;
          show("client");
        });
        acts.appendChild(open);
        tr.appendChild(acts);

        body.appendChild(tr);
      });

      var counts = byId("board-counts");
      clear(counts);
      var totals = data.totals;
      [
        { n: totals.over, l: "over", c: "red" },
        { n: totals.watch, l: "to watch", c: "amber" },
        { n: totals.clear, l: "inside", c: "green" },
        { n: totals.inactive, l: "not on retainer", c: "grey" }
      ].forEach(function (item) {
        var box = el("div", "c " + item.c);
        box.appendChild(el("div", "n", item.n));
        box.appendChild(el("div", "l", item.l));
        counts.appendChild(box);
      });
      var burn = el("div", "c");
      burn.appendChild(el("div", "n", pct(totals.burnBP)));
      burn.appendChild(el("div", "l", "of all hours sold"));
      counts.appendChild(burn);
      var creep = el("div", "c" + (totals.creepMinutes > 0 ? " amber" : ""));
      creep.appendChild(el("div", "n", mins(totals.creepMinutes)));
      creep.appendChild(el("div", "l", "out of scope"));
      counts.appendChild(creep);
    }).catch(fail);
  }

  /* ---------- one client ---------- */

  function drawClient() {
    var client = byId("client").value;
    var body = byId("client-body");
    clear(body);
    if (!client) {
      body.appendChild(el("p", "empty", "Add a retainer first, under Retainers & scope."));
      return;
    }
    var symbol = symbolFor(client);

    api("GET", "/api/burn" + query(scope({ client: client }))).then(function (burn) {
      clear(body);

      var verdict = el("div", "verdict " + burn.status);
      verdict.appendChild(el("div", "k", burn.period + " · as at " + burn.asOf));
      verdict.appendChild(el("p", "v", burn.headline));
      verdict.appendChild(el("p", "sub", burn.creep.verdict));
      body.appendChild(verdict);

      body.appendChild(meter(burn.burnBP, burn.projectedBP, burn.status, true));

      var figs = el("div", "figs");
      function fig(key, value, note, tone) {
        var box = el("div", "f" + (tone ? " " + tone : ""));
        box.appendChild(el("div", "k", key));
        box.appendChild(el("div", "v", value));
        if (note) box.appendChild(el("div", "n", note));
        figs.appendChild(box);
      }
      var contracted = burn.basis === "fee"
        ? money(burn.contractedValue, symbol)
        : mins(burn.contractedMinutes);
      fig("Contracted", contracted, burn.allowance.proRated
        ? "pro-rated to " + mins(burn.allowance.minutes) + " for a part month"
        : (burn.allowance.partial ? "a part month, charged in full" : "a whole month"));
      if (burn.carryInMinutes > 0) {
        fig("Rolled over", mins(burn.carryInMinutes),
          burn.carryInCapped ? "the cap forfeited the rest" : "unused from earlier months");
      }
      fig("Available", mins(burn.availableMinutes), money(burn.availableValue, symbol));
      fig("Used", mins(burn.countedMinutes), money(burn.countedValue, symbol));
      if (burn.billedMinutes > 0) {
        fig("Invoiced separately", mins(burn.billedMinutes), "signed change orders, not counted above");
      }
      if (burn.overMinutes > 0) {
        fig("Over by", mins(burn.overMinutes), money(burn.overValue, symbol), "bad");
      } else {
        fig("Left", mins(burn.remainingMinutes), money(burn.remainingValue, symbol), "good");
      }
      if (!burn.closed && !burn.notStarted) {
        fig("On pace to finish at", pct(burn.projectedBP),
          mins(burn.projectedMinutes) + " · day " + burn.elapsedDays + " of " + burn.allowance.activeDays);
      }
      if (burn.carryOutMinutes > 0) {
        fig("Would carry out", mins(burn.carryOutMinutes),
          burn.carryOutCapped ? "capped" : "if nothing more is logged");
      }
      fig("Out of scope", mins(burn.creep.creepMinutes),
        pct(burn.creep.shareBP) + " of the retainer · " + money(burn.creep.changeOrderValue, symbol),
        burn.creep.level === "flag" ? "bad" : "");
      body.appendChild(figs);

      /* what the agreement covers, and how much of each has gone */
      if (burn.creep.scope.length) {
        body.appendChild(el("h3", "sub", "What the agreement covers"));
        var wrap = el("div", "tablewrap");
        var table = el("table", "breakdown");
        var head = el("thead");
        var hr = el("tr");
        ["Scope item", "Allowance", "Logged", "Used", "Over"].forEach(function (h, i) {
          hr.appendChild(el("th", i > 0 ? "num" : null, h));
        });
        head.appendChild(hr);
        table.appendChild(head);
        var tbody = el("tbody");
        burn.creep.scope.forEach(function (line) {
          var tr = el("tr");
          if (line.overMinutes > 0) tr.className = "gone";
          var name = el("td", "name", line.label);
          if (line.note) name.appendChild(el("span", "sub2", line.note));
          tr.appendChild(name);
          tr.appendChild(el("td", "num mono", line.bounded ? mins(line.allowanceMinutes) : "no ceiling"));
          tr.appendChild(el("td", "num mono", mins(line.loggedMinutes)));
          tr.appendChild(el("td", "num mono", line.bounded ? pct(line.usedBP) : "—"));
          tr.appendChild(el("td", "num mono", line.overMinutes > 0 ? mins(line.overMinutes) : "—"));
          tbody.appendChild(tr);
        });
        table.appendChild(tbody);
        wrap.appendChild(table);
        body.appendChild(wrap);
      }

      /* the creep itself, line by line */
      if (burn.creep.lines.length) {
        body.appendChild(el("h3", "sub", "Work outside the agreement"));
        var list = el("div", "creeplist");
        burn.creep.lines.forEach(function (line) {
          var row = el("div", "creep");
          var what = el("div", "what", line.label);
          what.appendChild(el("span", "why", line.detail));
          row.appendChild(what);
          row.appendChild(el("span", "mins", mins(line.minutes)));
          row.appendChild(el("span", "val", money(line.value, symbol)));
          list.appendChild(row);
        });
        body.appendChild(list);

        var acts = el("div", "btnrow");
        var draft = el("button", "btn primary", "Draft a change order");
        draft.type = "button";
        draft.addEventListener("click", function () {
          byId("o-client").value = client;
          show("order");
          drawOrder();
          runOrder();
        });
        acts.appendChild(draft);
        body.appendChild(acts);
      }

      drawLedger(body, client);
    }).catch(function (err) {
      clear(body);
      body.appendChild(el("p", "empty", err.message));
    });
  }

  function drawLedger(body, client) {
    api("GET", "/api/ledger" + query(scope({ client: client }))).then(function (data) {
      if (!data.rows.length) return;
      body.appendChild(el("h3", "sub", "Month by month"));
      var wrap = el("div", "tablewrap");
      var table = el("table", "breakdown");
      var head = el("thead");
      var hr = el("tr");
      ["Month", "Allowance", "Rolled in", "Available", "Used", "Left", "Out of scope", "Rolled out", "Burn"]
        .forEach(function (h, i) { hr.appendChild(el("th", i > 0 ? "num" : null, h)); });
      head.appendChild(hr);
      table.appendChild(head);
      var tbody = el("tbody");
      data.rows.forEach(function (row) {
        var tr = el("tr");
        if (row.status === "over") tr.className = "gone";
        else if (row.status === "watch") tr.className = "warn";
        tr.appendChild(el("td", "name", row.period));
        tr.appendChild(el("td", "num mono", row.active ? mins(row.allowanceMinutes) : "—"));
        tr.appendChild(el("td", "num mono", row.carryInMinutes ? mins(row.carryInMinutes) : "—"));
        tr.appendChild(el("td", "num mono", mins(row.availableMinutes)));
        tr.appendChild(el("td", "num mono", mins(row.countedMinutes)));
        tr.appendChild(el("td", "num mono",
          row.overMinutes > 0 ? "-" + mins(row.overMinutes) : mins(row.remainingMinutes)));
        tr.appendChild(el("td", "num mono", row.creepMinutes ? mins(row.creepMinutes) : "—"));
        var out = el("td", "num mono", row.carryOutMinutes ? mins(row.carryOutMinutes) : "—");
        if (row.carryOutCapped) out.appendChild(el("span", "sub2", "capped"));
        tr.appendChild(out);
        tr.appendChild(el("td", "num mono", pct(row.burnBP)));
        tbody.appendChild(tr);
      });
      table.appendChild(tbody);
      wrap.appendChild(table);
      body.appendChild(wrap);
    }).catch(fail);
  }

  /* ---------- log work ---------- */

  function drawLog() {
    fillScopeSelect();
    var body = byId("log-table").querySelector("tbody");
    clear(body);

    var month = period();
    var rows = (state ? state.entries : []).filter(function (e) {
      return !month || e.on.slice(0, 7) === month;
    });
    byId("log-empty").hidden = rows.length > 0;
    byId("log-table").parentNode.hidden = rows.length === 0;

    rows.forEach(function (entry) {
      var tr = el("tr");
      tr.appendChild(el("td", "mono", entry.on));
      tr.appendChild(el("td", null, entry.client));

      var r = retainerFor(entry.client);
      var label = "";
      if (entry.scopeRef && r) {
        r.scope.forEach(function (item) { if (item.ref === entry.scopeRef) label = item.label; });
      }
      var scopeCell = el("td", null, label || "out of scope");
      if (!label) scopeCell.appendChild(el("span", "sub2", "counted as creep"));
      tr.appendChild(scopeCell);

      var task = el("td", null, entry.task);
      if (entry.billed) task.appendChild(el("span", "sub2", "invoiced on a change order"));
      if (entry.note) task.appendChild(el("span", "sub2", entry.note));
      tr.appendChild(task);

      tr.appendChild(el("td", "num mono", mins(entry.minutes)));
      tr.appendChild(el("td", null, entry.who || "—"));

      var acts = el("td", "acts");
      var edit = el("button", null, "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { loadEntry(entry); });
      var remove = el("button", "danger", "Delete");
      remove.type = "button";
      remove.addEventListener("click", function () {
        api("DELETE", "/api/entry" + query({ id: entry.id })).then(function () {
          flash("Deleted.", "ok");
          return refresh();
        }).then(drawLog).catch(fail);
      });
      acts.appendChild(edit);
      acts.appendChild(remove);
      tr.appendChild(acts);

      body.appendChild(tr);
    });
  }

  function fillScopeSelect() {
    var client = byId("l-client").value;
    var select = byId("l-scope");
    var chosen = select.value;
    clear(select);
    var none = el("option", null, "— not in the agreement (out of scope) —");
    none.value = "";
    select.appendChild(none);
    var r = retainerFor(client);
    if (r) {
      r.scope.forEach(function (item) {
        var option = el("option", null, item.label +
          (item.allowanceMinutes ? " (allowance " + mins(item.allowanceMinutes) + ")" : ""));
        option.value = item.ref;
        select.appendChild(option);
      });
    }
    select.value = chosen;
  }

  function loadEntry(entry) {
    byId("l-id").value = entry.id;
    byId("l-client").value = entry.client;
    fillScopeSelect();
    byId("l-date").value = entry.on;
    byId("l-minutes").value = mins(entry.minutes);
    byId("l-scope").value = entry.scopeRef || "";
    byId("l-task").value = entry.task;
    byId("l-who").value = entry.who || "";
    byId("l-note").value = entry.note || "";
    byId("l-billed").checked = !!entry.billed;
    byId("l-save").textContent = "Save the change";
    show("log");
  }

  function resetLogForm() {
    byId("l-id").value = "";
    byId("l-minutes").value = "";
    byId("l-task").value = "";
    byId("l-note").value = "";
    byId("l-billed").checked = false;
    byId("l-scope").value = "";
    byId("l-save").textContent = "Log it";
  }

  byId("l-reset").addEventListener("click", resetLogForm);
  byId("l-client").addEventListener("change", fillScopeSelect);

  byId("log-form").addEventListener("submit", function (event) {
    event.preventDefault();
    var payload = {
      id: byId("l-id").value || "",
      client: byId("l-client").value,
      on: byId("l-date").value,
      minutes: 0,
      scopeRef: byId("l-scope").value,
      task: byId("l-task").value,
      who: byId("l-who").value,
      note: byId("l-note").value,
      billed: byId("l-billed").checked
    };
    // The duration is parsed by the Go side, which knows every form a person
    // types. The page sends it as minutes only because the field is an
    // integer; "1h 30m" is converted by asking the tool, not by guessing.
    parseDuration(byId("l-minutes").value).then(function (minutes) {
      payload.minutes = minutes;
      return api("PUT", "/api/entry", payload);
    }).then(function () {
      flash("Logged.", "ok");
      resetLogForm();
      return refresh();
    }).then(function () {
      drawLog();
    }).catch(fail);
  });

  /* parseDuration turns what somebody typed into minutes. The forms are few
     and fixed, so the page reads them itself rather than making a round trip
     for every keystroke-sized field; the Go side re-validates whatever
     arrives, and refuses anything this misreads. */
  function parseDuration(raw) {
    return new Promise(function (resolve, reject) {
      var text = String(raw || "").toLowerCase().replace(/\s+/g, "");
      if (!text) return reject(new Error("how long did it take?"));
      var match;
      if ((match = /^(\d+):([0-5]?\d)$/.exec(text))) {
        return resolve(Number(match[1]) * 60 + Number(match[2]));
      }
      if ((match = /^(\d+)h(?:(\d+)m?)?$/.exec(text))) {
        return resolve(Number(match[1]) * 60 + Number(match[2] || 0));
      }
      if ((match = /^(\d+)m$/.exec(text))) {
        return resolve(Number(match[1]));
      }
      if ((match = /^(\d+)(?:\.(\d{1,2}))?$/.exec(text))) {
        var hours = Number(match[1]);
        var frac = match[2] ? Number(match[2]) / Math.pow(10, match[2].length) : 0;
        var total = hours * 60 + frac * 60;
        if (Math.abs(total - Math.round(total)) > 1e-9) {
          return reject(new Error("\"" + raw + "\" is not a whole number of minutes; type it as 1h 20m instead"));
        }
        return resolve(Math.round(total));
      }
      reject(new Error("\"" + raw + "\" is not a duration; try 1h 30m, 90m, 1.5 or 1:30"));
    });
  }

  /* ---------- change order ---------- */

  function drawOrder() {
    var client = byId("o-client").value;
    byId("o-rate-symbol").textContent = symbolFor(client) || "";
    var r = retainerFor(client);
    if (r) {
      byId("o-rate").placeholder = String(Math.floor(
        (r.changeOrderRatePerHour || r.ratePerHour) / 100));
    }
  }

  function runOrder() {
    var client = byId("o-client").value;
    var body = byId("order-body");
    clear(body);
    if (!client) {
      body.appendChild(el("p", "empty", "Add a retainer first."));
      return;
    }
    var params = scope({ client: client, rate: byId("o-rate").value });
    byId("o-download").setAttribute("href", "api/change-order.txt" + query(params));

    api("GET", "/api/change-order" + query(params)).then(function (order) {
      lastOrder = order;
      clear(body);
      var symbol = symbolFor(client);

      var verdict = el("div", "verdict " + (order.needed ? "over" : "clear"));
      verdict.appendChild(el("div", "k", order.needed ? "worth sending" : "nothing to send"));
      verdict.appendChild(el("p", "v", order.needed
        ? mins(order.totalMinutes) + " outside the agreement, " + money(order.totalValue, symbol)
        : "No change order needed"));
      verdict.appendChild(el("p", "sub", order.reason));
      body.appendChild(verdict);

      if (order.lines.length) {
        var list = el("div", "creeplist");
        order.lines.forEach(function (line) {
          var row = el("div", "creep");
          var what = el("div", "what", line.label);
          what.appendChild(el("span", "why", line.detail));
          row.appendChild(what);
          row.appendChild(el("span", "mins", mins(line.minutes)));
          row.appendChild(el("span", "val", money(line.value, symbol)));
          list.appendChild(row);
        });
        body.appendChild(list);
      }

      var sheet = el("div", "sheet");
      sheet.appendChild(el("p", "why",
        "A draft, in your words to change. It carries no terms and no signature block: those belong to your own contract."));
      sheet.appendChild(el("pre", null, order.text));
      body.appendChild(sheet);
    }).catch(function (err) {
      clear(body);
      body.appendChild(el("p", "empty", err.message));
    });
  }

  byId("o-run").addEventListener("click", runOrder);
  byId("o-client").addEventListener("change", function () { drawOrder(); runOrder(); });
  byId("o-print").addEventListener("click", function () { window.print(); });

  /* ---------- retainers and scope ---------- */

  function drawRetainers() {
    var body = byId("retainer-table").querySelector("tbody");
    clear(body);
    var list = state ? state.retainers : [];
    byId("retainer-empty").hidden = list.length > 0;
    byId("retainer-table").parentNode.hidden = list.length === 0;

    list.forEach(function (r) {
      var symbol = symbolFor(r.client);
      var tr = el("tr");
      tr.appendChild(el("td", "name", r.client));
      tr.appendChild(el("td", "mono", r.basis === "fee"
        ? money(r.contractedFee, symbol) + " a month"
        : mins(r.contractedMinutes) + " a month"));
      tr.appendChild(el("td", "mono", money(r.ratePerHour, symbol) +
        (r.changeOrderRatePerHour ? " / " + money(r.changeOrderRatePerHour, symbol) : "")));
      tr.appendChild(el("td", null, r.scope.length ? String(r.scope.length) : "none written down"));
      tr.appendChild(el("td", "mono", r.rollover
        ? (r.rolloverCapMinutes ? "up to " + mins(r.rolloverCapMinutes) : "uncapped")
        : "no"));

      var acts = el("td", "acts");
      var edit = el("button", null, "Edit");
      edit.type = "button";
      edit.addEventListener("click", function () { loadRetainer(r); });
      acts.appendChild(edit);
      tr.appendChild(acts);
      body.appendChild(tr);
    });
  }

  function scopeRowNode(item) {
    var row = el("div", "scope-row");

    var labelField = el("div", "field");
    var labelLabel = el("label", null, "What it covers");
    var labelBox = el("div", "inp");
    var label = el("input");
    label.type = "text";
    label.value = item.label || "";
    label.placeholder = "Monthly SEO report";
    labelBox.appendChild(label);
    labelField.appendChild(labelLabel);
    labelField.appendChild(labelBox);
    row.appendChild(labelField);

    var allowField = el("div", "field");
    allowField.appendChild(el("label", null, "Allowance"));
    var allowBox = el("div", "inp");
    var allowance = el("input");
    allowance.type = "text";
    allowance.value = item.allowanceMinutes ? mins(item.allowanceMinutes) : "";
    allowance.placeholder = "8h";
    allowBox.appendChild(allowance);
    allowField.appendChild(allowBox);
    row.appendChild(allowField);

    var noteField = el("div", "field");
    noteField.appendChild(el("label", null, "Note"));
    var noteBox = el("div", "inp");
    var note = el("input");
    note.type = "text";
    note.value = item.note || "";
    noteBox.appendChild(note);
    noteField.appendChild(noteBox);
    row.appendChild(noteField);

    var remove = el("button", null, "Remove");
    remove.type = "button";
    remove.addEventListener("click", function () {
      var index = scopeRows.indexOf(entry);
      if (index >= 0) scopeRows.splice(index, 1);
      row.parentNode.removeChild(row);
    });
    row.appendChild(remove);

    var entry = { node: row, label: label, allowance: allowance, note: note, ref: item.ref || "" };
    scopeRows.push(entry);
    return row;
  }

  function addScopeRow(item) {
    byId("scope-rows").appendChild(scopeRowNode(item || {}));
  }

  byId("scope-add").addEventListener("click", function () { addScopeRow(); });

  function loadRetainer(r) {
    byId("r-client").value = r.client;
    byId("r-currency").value = r.currency;
    byId("r-basis").value = r.basis;
    byId("r-hours").value = r.contractedMinutes ? mins(r.contractedMinutes) : "";
    byId("r-fee").value = r.contractedFee ? money(r.contractedFee, "") : "";
    byId("r-rate").value = r.ratePerHour ? money(r.ratePerHour, "") : "";
    byId("r-corate").value = r.changeOrderRatePerHour ? money(r.changeOrderRatePerHour, "") : "";
    byId("r-starts").value = r.startsOn || "";
    byId("r-ends").value = r.endsOn || "";
    byId("r-cap").value = r.rolloverCapMinutes ? mins(r.rolloverCapMinutes) : "";
    byId("r-prorate").checked = !!r.proRatePartialPeriods;
    byId("r-rollover").checked = !!r.rollover;
    byId("r-watch").value = r.watchSharePct;
    byId("r-flag").value = r.flagSharePct;
    byId("r-note").value = r.note || "";

    scopeRows = [];
    clear(byId("scope-rows"));
    r.scope.forEach(addScopeRow);
    byId("r-delete").hidden = false;
    onBasisChange();
    show("clients");
  }

  function resetRetainerForm() {
    byId("retainer-form").reset();
    byId("r-watch").value = state ? state.defaults.watchSharePct : 5;
    byId("r-flag").value = state ? state.defaults.flagSharePct : 10;
    byId("r-prorate").checked = true;
    scopeRows = [];
    clear(byId("scope-rows"));
    addScopeRow();
    byId("r-delete").hidden = true;
    onBasisChange();
    updateSymbols();
  }

  byId("r-reset").addEventListener("click", resetRetainerForm);

  function onBasisChange() {
    var fee = byId("r-basis").value === "fee";
    byId("r-fee-field").hidden = !fee;
    byId("r-hours-field").hidden = fee;
  }
  byId("r-basis").addEventListener("change", onBasisChange);

  function updateSymbols() {
    var code = byId("r-currency").value;
    var symbol = "";
    if (state) {
      state.currencies.forEach(function (c) { if (c.code === code) symbol = c.symbol; });
    }
    Array.prototype.slice.call(document.querySelectorAll(".r-symbol")).forEach(function (node) {
      node.textContent = symbol;
    });
  }
  byId("r-currency").addEventListener("change", updateSymbols);

  byId("retainer-form").addEventListener("submit", function (event) {
    event.preventDefault();

    var jobs = [];
    var scopeItems = [];
    scopeRows.forEach(function (row) {
      var label = row.label.value.trim();
      if (!label) return;
      var item = { ref: row.ref, label: label, allowanceMinutes: 0, note: row.note.value.trim() };
      scopeItems.push(item);
      if (row.allowance.value.trim()) {
        jobs.push(parseDuration(row.allowance.value).then(function (m) { item.allowanceMinutes = m; }));
      }
    });

    var payload = {
      client: byId("r-client").value,
      currency: byId("r-currency").value,
      basis: byId("r-basis").value,
      ratePerHour: byId("r-rate").value.trim() || "0",
      contractedMinutes: 0,
      contractedFee: byId("r-fee").value.trim() || "0",
      startsOn: byId("r-starts").value,
      endsOn: byId("r-ends").value,
      proRatePartialPeriods: byId("r-prorate").checked,
      rollover: byId("r-rollover").checked,
      rolloverCapMinutes: 0,
      changeOrderRatePerHour: byId("r-corate").value.trim() || "0",
      watchSharePct: Number(byId("r-watch").value || 0),
      flagSharePct: Number(byId("r-flag").value || 0),
      scope: scopeItems,
      note: byId("r-note").value
    };
    if (byId("r-hours").value.trim()) {
      jobs.push(parseDuration(byId("r-hours").value).then(function (m) { payload.contractedMinutes = m; }));
    }
    if (byId("r-cap").value.trim()) {
      jobs.push(parseDuration(byId("r-cap").value).then(function (m) { payload.rolloverCapMinutes = m; }));
    }

    Promise.all(jobs).then(function () {
      return api("PUT", "/api/retainer", payload);
    }).then(function () {
      flash("Saved.", "ok");
      return refresh();
    }).then(function () {
      drawRetainers();
    }).catch(fail);
  });

  byId("r-delete").addEventListener("click", function () {
    var client = byId("r-client").value;
    if (!client) return;
    if (!window.confirm("Remove " + client + " and every work log line against them? This cannot be undone.")) return;
    api("DELETE", "/api/retainer" + query({ client: client })).then(function (out) {
      flash("Removed " + out.client + " and " + out.removedEntries + " work log lines.", "ok");
      resetRetainerForm();
      return refresh();
    }).then(drawRetainers).catch(fail);
  });

  /* ---------- data ---------- */

  byId("agency-form").addEventListener("submit", function (event) {
    event.preventDefault();
    api("PUT", "/api/agency", { agency: byId("a-name").value }).then(function (fresh) {
      state = fresh;
      flash("Saved.", "ok");
    }).catch(fail);
  });

  byId("import-file").addEventListener("change", function (event) {
    var file = event.target.files && event.target.files[0];
    if (!file) return;
    var mode = "merge";
    Array.prototype.slice.call(document.querySelectorAll("[name=import-mode]")).forEach(function (radio) {
      if (radio.checked) mode = radio.value;
    });
    var reader = new FileReader();
    reader.onload = function () {
      fetch("api/worklog.csv" + query({ mode: mode }), {
        method: "POST",
        headers: { "Content-Type": "text/csv" },
        body: reader.result
      }).then(function (response) {
        return response.json().then(function (payload) {
          if (!response.ok) throw new Error(payload.error || ("the tool returned " + response.status));
          return payload;
        });
      }).then(function (out) {
        var report = byId("import-report");
        clear(report);
        report.appendChild(el("p", "note",
          out.imported + " lines read, " + out.entries + " now on the work log (" + out.mode + ")."));
        if (out.warnings.length) {
          var list = el("ul", "warn-list");
          out.warnings.forEach(function (w) { list.appendChild(el("li", null, w)); });
          report.appendChild(list);
        }
        flash("Imported.", "ok");
        return refresh();
      }).then(function () {
        drawLog();
      }).catch(fail);
    };
    reader.readAsText(file);
    event.target.value = "";
  });

  /* ---------- loading ---------- */

  function fillClientSelects() {
    ["client", "l-client", "o-client"].forEach(function (id) {
      var select = byId(id);
      var chosen = select.value;
      clear(select);
      state.retainers.forEach(function (r) {
        var option = el("option", null, r.client);
        option.value = r.client;
        select.appendChild(option);
      });
      if (chosen) select.value = chosen;
      if (!select.value && state.retainers.length) select.value = state.retainers[0].client;
    });
  }

  function refresh() {
    return api("GET", "/api/state").then(function (fresh) {
      state = fresh;
      byId("data-file").textContent = fresh.dataFile.split("/").pop();
      byId("data-file").title = fresh.dataFile;
      byId("data-file-full").textContent = fresh.dataFile;
      byId("a-name").value = fresh.agency || "";
      fillClientSelects();
      return fresh;
    });
  }

  function start() {
    api("GET", "/api/state").then(function (fresh) {
      state = fresh;

      var currency = byId("r-currency");
      clear(currency);
      fresh.currencies.forEach(function (c) {
        var option = el("option", null, c.code + "  " + c.symbol);
        option.value = c.code;
        currency.appendChild(option);
      });

      byId("period").value = fresh.period;
      byId("asof").value = fresh.today;
      byId("l-date").value = fresh.today;
      byId("r-starts").value = fresh.period + "-01";

      byId("data-file").textContent = fresh.dataFile.split("/").pop();
      byId("data-file").title = fresh.dataFile;
      byId("data-file-full").textContent = fresh.dataFile;
      byId("a-name").value = fresh.agency || "";

      fillClientSelects();
      resetRetainerForm();
      show("board");
    }).catch(fail);
  }

  byId("period").addEventListener("change", function () {
    var active = document.querySelector("[data-tab][aria-pressed=true]");
    show(active ? active.getAttribute("data-tab") : "board");
  });
  byId("asof").addEventListener("change", function () {
    // Looking at another day almost always means looking at that day's month:
    // a December date against a November period reads as a closed month and
    // hides the projection the date was chosen for. The month stays editable
    // on its own for the times somebody does want them apart.
    var day = byId("asof").value;
    if (day) byId("period").value = day.slice(0, 7);
    var active = document.querySelector("[data-tab][aria-pressed=true]");
    show(active ? active.getAttribute("data-tab") : "board");
  });
  byId("client").addEventListener("change", drawClient);

  start();
})();
