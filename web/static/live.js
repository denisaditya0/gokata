// Live event timeline for running run pages. No auto-run loop: one EventSource
// replays persisted events, then stops when the stream closes.
(function () {
  "use strict";
  var table = document.getElementById("event-timeline");
  if (!table || table.getAttribute("data-live") !== "true") {
    return;
  }
  if (typeof EventSource === "undefined") {
    return;
  }
  var url = table.getAttribute("data-events-url");
  if (!url) {
    return;
  }
  var body = table.querySelector("tbody");
  if (!body) {
    return;
  }
  var source = new EventSource(url);
  var cleared = false;
  source.onmessage = function (event) {
    var record;
    try {
      record = JSON.parse(event.data);
    } catch (err) {
      return;
    }
    if (!cleared) {
      body.textContent = "";
      cleared = true;
    }
    var row = document.createElement("tr");
    row.setAttribute("data-slot", "table-row");
    row.className = "hover:bg-muted/50 data-[state=selected]:bg-muted border-b transition-colors has-aria-expanded:bg-muted/50";
    var time = document.createElement("td");
    time.setAttribute("data-slot", "table-cell");
    time.className = "p-2 align-middle whitespace-nowrap font-mono text-xs text-muted-foreground";
    time.textContent = record.timestamp || "";
    var type = document.createElement("td");
    type.setAttribute("data-slot", "table-cell");
    type.className = "p-2 align-middle whitespace-nowrap";
    type.textContent = record.type || "";
    var data = document.createElement("td");
    data.setAttribute("data-slot", "table-cell");
    data.className = "p-2 align-middle";
    var code = document.createElement("code");
    code.textContent = record.data === undefined ? "" : JSON.stringify(record.data);
    data.appendChild(code);
    row.appendChild(time);
    row.appendChild(type);
    row.appendChild(data);
    body.appendChild(row);
    while (body.rows.length > 500) {
      body.deleteRow(0);
    }
  };
  source.onerror = function () {
    source.close();
  };
})();
