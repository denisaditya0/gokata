// Gokata flow graph renderer — dependency-free SVG node-link view.
// Renders {nodes, edges, scenarios} from journey.json in a layered layout:
// scenario entry nodes in column 0, then steps in columns by path depth.
// Cross-service edges are dashed + red, matching the journey concept.
//
// Exposes window.GokataGraph.mount(container, data, {onNodeClick, onScenarioClick}).

(function () {
  const SVC_COLORS = [
    "#58a6ff", "#3fb950", "#bc8cff", "#f0883e", "#39c5cf",
    "#db61a2", "#d29922", "#7ee787",
  ];

  function serviceColor(service, allServices) {
    const i = allServices.indexOf(service);
    return SVC_COLORS[(i < 0 ? 0 : i) % SVC_COLORS.length];
  }

  function layout(data) {
    // Build a per-scenario path of node ids (excluding the synthetic start).
    const paths = data.scenarios
      .filter((s) => s.steps && s.steps.length > 0)
      .map((s) => ({
        name: s.name,
        service: s.service,
        journey: s.journey,
        steps: s.steps,
      }));

    // Depth of each shared step node = max steps before it along any path.
    const depth = new Map();
    for (const p of paths) {
      p.steps.forEach((st, i) => {
        const id = "n_" + sanitize(st.service + "_" + st.endpoint + "_" + st.condition);
        depth.set(id, Math.max(depth.get(id) ?? 0, i));
      });
    }

    // Column assignment: starts = col 0, steps = depth+1.
    const columns = new Map(); // col -> [nodeId]
    const add = (col, id) => {
      if (!columns.has(col)) columns.set(col, []);
      const arr = columns.get(col);
      if (!arr.includes(id)) arr.push(id);
    };

    paths.forEach((p, pi) => {
      add(0, "start_" + sanitize(p.name));
      p.steps.forEach((st, i) => {
        const id = "n_" + sanitize(st.service + "_" + st.endpoint + "_" + st.condition);
        add(i + 1, id);
      });
    });

    // Order each column to reduce edge crossings: by service, then id.
    const nodeMeta = new Map();
    data.nodes.forEach((n) => nodeMeta.set(n.id, n));
    for (const [col, ids] of columns) {
      ids.sort((a, b) => {
        const ma = nodeMeta.get(a), mb = nodeMeta.get(b);
        if (ma && mb) {
          if (ma.service !== mb.service) return ma.service.localeCompare(mb.service);
          return ma.label.localeCompare(mb.label);
        }
        // start nodes sort by scenario name (encoded in id)
        return a.localeCompare(b);
      });
    }

    return { paths, depth, columns, nodeMeta };
  }

  function sanitize(s) {
    return String(s).replace(/[^a-zA-Z0-9]/g, "_");
  }

  const NODE_W = 190, NODE_H = 46, COL_GAP = 90, ROW_GAP = 22, PAD = 40;

  function mount(container, data, opts) {
    opts = opts || {};
    const services = data.services || [];
    const { paths, columns, nodeMeta } = layout(data);
    const activeIds = opts.activeIds || null;
    const dimming = !!opts.dimming && activeIds && activeIds.size > 0;
    const isActive = (id) => !dimming || activeIds.has(id);

    // Position every node.
    const pos = new Map();
    let maxRows = 0;
    const sortedCols = [...columns.keys()].sort((a, b) => a - b);
    for (const col of sortedCols) {
      const ids = columns.get(col);
      maxRows = Math.max(maxRows, ids.length);
    }
    const colCount = sortedCols.length;
    const width = PAD * 2 + colCount * NODE_W + (colCount - 1) * COL_GAP;
    const height = PAD * 2 + maxRows * (NODE_H + ROW_GAP);

    for (const col of sortedCols) {
      const ids = columns.get(col);
      const colX = PAD + col * (NODE_W + COL_GAP);
      const totalH = ids.length * NODE_H + (ids.length - 1) * ROW_GAP;
      const startY = PAD + (height - PAD * 2 - totalH) / 2;
      ids.forEach((id, i) => {
        pos.set(id, { x: colX, y: startY + i * (NODE_H + ROW_GAP) });
      });
    }

    // Build edges with geometry.
    const edges = [];
    for (const p of paths) {
      const startId = "start_" + sanitize(p.name);
      let prev = startId;
      p.steps.forEach((st, i) => {
        const id = "n_" + sanitize(st.service + "_" + st.endpoint + "_" + st.condition);
        edges.push({
          from: prev, to: id, scenario: p.name,
          cross: prev !== startId &&
            nodeMeta.get(prev) && nodeMeta.get(id) &&
            nodeMeta.get(prev).service !== nodeMeta.get(id).service,
        });
        prev = id;
      });
    }

    // --- Assemble SVG ---
    const ns = "http://www.w3.org/2000/svg";
    const svg = document.createElementNS(ns, "svg");
    svg.setAttribute("viewBox", `0 0 ${width} ${height}`);
    svg.setAttribute("width", width);
    svg.setAttribute("height", height);
    svg.classList.add("gokata-svg");

    const defs = document.createElementNS(ns, "defs");
    defs.innerHTML = `
      <marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5"
        markerWidth="7" markerHeight="7" orient="auto-start-reverse">
        <path d="M0,0 L10,5 L0,10 z" fill="#6e7681"/>
      </marker>
      <marker id="arrow-cross" viewBox="0 0 10 10" refX="9" refY="5"
        markerWidth="7" markerHeight="7" orient="auto-start-reverse">
        <path d="M0,0 L10,5 L0,10 z" fill="#f85149"/>
      </marker>`;
    svg.appendChild(defs);

    const edgeLayer = document.createElementNS(ns, "g");
    const nodeLayer = document.createElementNS(ns, "g");
    svg.appendChild(edgeLayer);
    svg.appendChild(nodeLayer);

    function center(id) {
      const p = pos.get(id);
      return { cx: p.x + NODE_W / 2, cy: p.y + NODE_H / 2, x: p.x, y: p.y };
    }

    // Edges first (so nodes paint on top).
    edges.forEach((e) => {
      if (!pos.has(e.from) || !pos.has(e.to)) return;
      const a = center(e.from), b = center(e.to);
      const x1 = a.x + NODE_W, y1 = a.cy;
      const x2 = b.x, y2 = b.cy;
      const mx = (x1 + x2) / 2;
      const path = document.createElementNS(ns, "path");
      path.setAttribute("d", `M${x1},${y1} C${mx},${y1} ${mx},${y2} ${x2},${y2}`);
      path.setAttribute("fill", "none");
      path.setAttribute("stroke", e.cross ? "#f85149" : "#6e7681");
      path.setAttribute("stroke-width", e.cross ? "2.4" : "1.6");
      if (e.cross) path.setAttribute("stroke-dasharray", "6 4");
      path.setAttribute("marker-end", e.cross ? "url(#arrow-cross)" : "url(#arrow)");
      const edgeActive = isActive(e.from) && isActive(e.to);
      path.setAttribute("opacity", edgeActive ? "0.9" : "0.12");
      const title = document.createElementNS(ns, "title");
      title.textContent = e.scenario;
      path.appendChild(title);
      edgeLayer.appendChild(path);
    });

    // Nodes.
    for (const [id, p] of pos) {
      const isStart = id.startsWith("start_");
      const meta = nodeMeta.get(id);
      const g = document.createElementNS(ns, "g");
      g.setAttribute("transform", `translate(${p.x},${p.y})`);
      g.classList.add("gokata-node");
      g.setAttribute("data-id", id);
      g.style.cursor = "pointer";
      if (!isActive(id)) g.setAttribute("opacity", "0.16");

      const rect = document.createElementNS(ns, "rect");
      rect.setAttribute("width", NODE_W);
      rect.setAttribute("height", NODE_H);
      rect.setAttribute("rx", isStart ? 22 : 8);
      rect.setAttribute("fill", isStart ? "#1c2330" : "#161b22");

      if (isStart) {
        const sc = data.scenarios.find((s) => "start_" + sanitize(s.name) === id);
        rect.setAttribute("stroke", sc && sc.journey ? "#d29922" : "#30363d");
        rect.setAttribute("stroke-width", sc && sc.journey ? "2" : "1.4");
      } else {
        const col = serviceColor(meta.service, services);
        rect.setAttribute("stroke", col);
        rect.setAttribute("stroke-width", "1.6");
      }
      g.appendChild(rect);

      // Service stripe for step nodes.
      if (!isStart && meta) {
        const stripe = document.createElementNS(ns, "rect");
        stripe.setAttribute("width", "4");
        stripe.setAttribute("height", NODE_H - 16);
        stripe.setAttribute("x", "0");
        stripe.setAttribute("y", "8");
        stripe.setAttribute("rx", "2");
        stripe.setAttribute("fill", serviceColor(meta.service, services));
        g.appendChild(stripe);
      }

      const text = document.createElementNS(ns, "text");
      text.setAttribute("x", isStart ? NODE_W / 2 : 14);
      text.setAttribute("y", NODE_H / 2 + 4);
      text.setAttribute("text-anchor", isStart ? "middle" : "start");
      text.setAttribute("fill", "#e6edf3");
      text.setAttribute("font-size", isStart ? "12.5" : "12.5");
      text.setAttribute("font-family", "system-ui, sans-serif");
      const label = isStart
        ? (data.scenarios.find((s) => "start_" + sanitize(s.name) === id) || {}).name
        : meta.label;
      text.textContent = truncate(label, isStart ? 26 : 24);
      g.appendChild(text);

      if (!isStart && meta) {
        const sub = document.createElementNS(ns, "text");
        sub.setAttribute("x", "14");
        sub.setAttribute("y", NODE_H - 10);
        sub.setAttribute("fill", serviceColor(meta.service, services));
        sub.setAttribute("font-size", "10");
        sub.setAttribute("font-family", "ui-monospace, monospace");
        sub.textContent = meta.service;
        g.appendChild(sub);
      }

      g.addEventListener("click", (ev) => {
        ev.stopPropagation();
        if (isStart) {
          const sc = data.scenarios.find((s) => "start_" + sanitize(s.name) === id);
          if (sc && opts.onScenarioClick) opts.onScenarioClick(sc);
        } else if (meta && opts.onNodeClick) {
          opts.onNodeClick(meta, data);
        }
      });
      g.addEventListener("mouseenter", () => rect.setAttribute("filter", "brightness(1.4)"));
      g.addEventListener("mouseleave", () => rect.removeAttribute("filter"));

      nodeLayer.appendChild(g);
    }

    container.innerHTML = "";
    const stage = document.createElement("div");
    stage.className = "gokata-stage";
    stage.appendChild(svg);
    container.appendChild(stage);
    return svg;
  }

  function truncate(s, n) {
    s = String(s || "");
    return s.length > n ? s.slice(0, n - 1) + "…" : s;
  }

  window.GokataGraph = { mount, sanitize, serviceColor };
})();
