// Pan/zoom flow canvas. Self-hosted, no dependencies; clicks stay normal
// links unless the pointer actually drags.
(function () {
  "use strict";
  var viewport = document.getElementById("flow-viewport");
  if (!viewport) {
    return;
  }
  var stage = document.getElementById("flow-stage");
  var svg = stage ? stage.querySelector("svg") : null;
  if (!stage || !svg) {
    return;
  }
  var state = {
    scale: 1, x: 0, y: 0,
    pending: false, dragging: false, moved: false,
    startX: 0, startY: 0, originX: 0, originY: 0
  };
  var suppressClick = false;
  var suppressTimer = 0;

  function viewSize() {
    return { w: viewport.clientWidth, h: viewport.clientHeight };
  }

  function apply() {
    stage.style.transform = "translate(" + state.x + "px," + state.y + "px) scale(" + state.scale + ")";
  }

  function svgSize() {
    var box = svg.viewBox && svg.viewBox.baseVal;
    var w = box && box.width ? box.width : parseFloat(svg.getAttribute("width")) || 920;
    var h = box && box.height ? box.height : parseFloat(svg.getAttribute("height")) || 420;
    return { w: w, h: h };
  }

  function fit() {
    var size = svgSize();
    var view = viewSize();
    // Fit height (keeps labels readable); a wider graph pans horizontally.
    var scale = view.h / size.h;
    if (!isFinite(scale) || scale <= 0) {
      scale = 1;
    }
    state.scale = Math.max(0.35, Math.min(scale, 1.15));
    var width = size.w * state.scale;
    state.x = width <= view.w ? (view.w - width) / 2 : 16;
    state.y = (view.h - size.h * state.scale) / 2;
    apply();
  }

  function zoom(factor, cx, cy) {
    var next = Math.max(0.25, Math.min(4, state.scale * factor));
    if (next === state.scale) {
      return;
    }
    var ratio = next / state.scale;
    state.x = cx - (cx - state.x) * ratio;
    state.y = cy - (cy - state.y) * ratio;
    state.scale = next;
    apply();
  }

  viewport.addEventListener("wheel", function (event) {
    event.preventDefault();
    var rect = viewport.getBoundingClientRect();
    zoom(event.deltaY < 0 ? 1.12 : 1 / 1.12, event.clientX - rect.left, event.clientY - rect.top);
  }, { passive: false });

  var controls = viewport.querySelectorAll("[data-flow-zoom]");
  for (var i = 0; i < controls.length; i++) {
    controls[i].addEventListener("click", function (event) {
      event.preventDefault();
      var view = viewSize();
      var action = this.getAttribute("data-flow-zoom");
      if (action === "in") {
        zoom(1.25, view.w / 2, view.h / 2);
      } else if (action === "out") {
        zoom(1 / 1.25, view.w / 2, view.h / 2);
      } else {
        fit();
      }
    });
  }

  viewport.addEventListener("pointerdown", function (event) {
    if (event.button !== 0 || (event.target && event.target.closest && event.target.closest(".flow-controls"))) {
      return;
    }
    state.pending = true;
    state.dragging = false;
    state.moved = false;
    state.startX = event.clientX;
    state.startY = event.clientY;
    state.originX = state.x;
    state.originY = state.y;
  });

  window.addEventListener("pointermove", function (event) {
    if (!state.pending) {
      return;
    }
    var dx = event.clientX - state.startX;
    var dy = event.clientY - state.startY;
    if (!state.dragging && Math.abs(dx) + Math.abs(dy) > 5) {
      state.dragging = true;
      state.moved = true;
      viewport.classList.add("dragging");
    }
    if (state.dragging) {
      state.x = state.originX + dx;
      state.y = state.originY + dy;
      apply();
    }
  });

  function endDrag() {
    if (!state.pending) {
      return;
    }
    state.pending = false;
    state.dragging = false;
    viewport.classList.remove("dragging");
    if (state.moved) {
      suppressClick = true;
      window.clearTimeout(suppressTimer);
      suppressTimer = window.setTimeout(function () {
        suppressClick = false;
      }, 0);
    }
  }
  window.addEventListener("pointerup", endDrag);
  window.addEventListener("pointercancel", endDrag);
  viewport.addEventListener("click", function (event) {
    if (suppressClick) {
      event.preventDefault();
      event.stopPropagation();
      suppressClick = false;
    }
  }, true);

  fit();
})();
