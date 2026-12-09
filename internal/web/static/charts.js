// Gráficos interativos do perfil do jogador (tooltip, troca de métrica e de período).
// Sem biblioteca: o SVG já vem pronto do servidor e este arquivo só dá vida a ele.
(function () {
  "use strict";
  var root = document.querySelector("[data-ix]");
  if (!root) return;

  // Mesmas medidas do gráfico de tendência desenhado em charts.go.
  var W = 720, H = 260, ML = 54, MR = 14, MT = 14, MB = 30, DENSE = 40;
  var NS = "http://www.w3.org/2000/svg";

  function qsa(el, sel) { return Array.prototype.slice.call(el.querySelectorAll(sel)); }
  function clamp(v, lo, hi) { return Math.max(lo, Math.min(hi, v)); }
  function f1(v) { return isFinite(v) ? v.toFixed(1) : "0"; }

  // ---------- tooltip ----------
  var tip = document.createElement("div");
  tip.className = "ix-tooltip";
  tip.setAttribute("role", "tooltip");
  tip.setAttribute("aria-hidden", "true");
  root.appendChild(tip);
  var cur = null;

  function hide() {
    if (cur) cur.classList.remove("on");
    cur = null;
    tip.classList.remove("on");
    qsa(root, ".ix-cross.on").forEach(function (c) { c.classList.remove("on"); });
  }
  function fill(label) {
    tip.textContent = "";
    label.split(" · ").forEach(function (part, i) {
      var n = document.createElement(i === 0 ? "b" : "div");
      n.textContent = part;
      tip.appendChild(n);
    });
  }
  function place(ax, ay) {
    var w = tip.offsetWidth, h = tip.offsetHeight;
    var left = clamp(ax - w / 2, 8, Math.max(8, window.innerWidth - w - 8));
    var top = ay - h - 10;
    if (top < 8) top = ay + 22;
    tip.style.left = Math.round(left) + "px";
    tip.style.top = Math.round(top) + "px";
  }
  function show(el, ax, ay) {
    if (cur && cur !== el) cur.classList.remove("on");
    cur = el;
    el.classList.add("on");
    fill(el.getAttribute("aria-label") || "");
    place(ax, ay);
    tip.classList.add("on");
    if (el.classList.contains("ix-pt")) {
      var svg = el.ownerSVGElement, cross = svg && svg.querySelector(".ix-cross");
      if (cross) {
        cross.setAttribute("x1", el.getAttribute("cx"));
        cross.setAttribute("x2", el.getAttribute("cx"));
        cross.classList.add("on");
      }
    }
  }
  function showAtRect(el) {
    var r = el.getBoundingClientRect();
    show(el, r.left + r.width / 2, r.top);
  }

  // O ponto da tendência mais perto do ponteiro, só entre os visíveis.
  function nearest(svg, clientX) {
    var r = svg.getBoundingClientRect();
    if (!r.width) return null;
    var x = (clientX - r.left) * (W / r.width), best = null, bd = Infinity;
    qsa(svg, ".ix-pt:not(.off)").forEach(function (c) {
      var d = Math.abs(parseFloat(c.getAttribute("cx")) - x);
      if (d < bd) { bd = d; best = c; }
    });
    return best;
  }

  function onPointer(e) {
    var t = e.target;
    if (!t || !t.closest) return;
    var el = t.closest(".ix-tip");
    if (el) {
      show(el, e.clientX, el.classList.contains("ix-row") || el.classList.contains("ix-cellg") ? e.clientY - 6 : el.getBoundingClientRect().top);
      return;
    }
    var svg = t.closest(".ix-trend-svg");
    if (svg && t.classList.contains("ix-hit")) {
      var c = nearest(svg, e.clientX);
      if (c) { showAtRect(c); return; }
    }
    hide();
  }
  root.addEventListener("pointermove", onPointer);
  root.addEventListener("pointerdown", onPointer);
  root.addEventListener("pointerleave", function (e) { if (e.pointerType === "mouse") hide(); });
  document.addEventListener("pointerdown", function (e) { if (!root.contains(e.target)) hide(); });
  document.addEventListener("scroll", hide, true);
  window.addEventListener("resize", hide);
  root.addEventListener("focusin", function (e) {
    var el = e.target.closest && e.target.closest(".ix-tip");
    if (el) showAtRect(el);
  });
  root.addEventListener("focusout", function (e) {
    if (e.target.closest && e.target.closest(".ix-tip")) hide();
  });

  // Setas, Home e End andam entre os pontos do mesmo gráfico (tabindex móvel: só um fica na ordem do Tab).
  root.addEventListener("keydown", function (e) {
    var el = e.target.closest && e.target.closest(".ix-tip");
    if (e.key === "Escape") { hide(); return; }
    if (!el) return;
    var plot = el.closest(".ix-plot");
    if (!plot) return;
    var list = qsa(plot, ".ix-tip:not(.off)"), i = list.indexOf(el), j = i;
    var vstep = plot.classList.contains("ix-heat") ? 6 : 1;
    switch (e.key) {
      case "ArrowRight": j = i + 1; break;
      case "ArrowLeft": j = i - 1; break;
      case "ArrowDown": j = i + vstep; break;
      case "ArrowUp": j = i - vstep; break;
      case "Home": j = 0; break;
      case "End": j = list.length - 1; break;
      default: return;
    }
    e.preventDefault();
    j = clamp(j, 0, list.length - 1);
    if (j === i || !list[j]) return;
    el.setAttribute("tabindex", "-1");
    list[j].setAttribute("tabindex", "0");
    list[j].focus();
  });
  qsa(root, ".ix-plot").forEach(function (plot) {
    qsa(plot, ".ix-tip").forEach(function (el) {
      if (el.getAttribute("tabindex") !== "0") el.setAttribute("tabindex", "-1");
    });
  });

  // ---------- abas (mapas, modos, mapa de calor, multi-kills, duplas) ----------
  function press(group, btn) {
    qsa(group, "button").forEach(function (b) { b.setAttribute("aria-pressed", b === btn ? "true" : "false"); });
  }
  root.addEventListener("click", function (e) {
    var btn = e.target.closest && e.target.closest("button.ix-btn");
    if (!btn) return;
    var tabs = btn.closest(".ix-tabs");
    if (tabs && btn.hasAttribute("data-tab")) {
      press(btn.parentNode, btn);
      qsa(tabs, ".ix-tabpanel").forEach(function (p) {
        p.hidden = p.getAttribute("data-panel") !== btn.getAttribute("data-tab");
        if (!p.hidden) toEnd(p);
      });
      hide();
      return;
    }
    var trend = btn.closest("[data-trend]");
    if (!trend) return;
    if (btn.hasAttribute("data-metric")) {
      press(btn.parentNode, btn);
      qsa(trend, ".ix-panel").forEach(function (p) {
        p.hidden = p.getAttribute("data-panel") !== btn.getAttribute("data-metric");
        if (!p.hidden) toEnd(p);
      });
      hide();
    } else if (btn.hasAttribute("data-period")) {
      press(btn.parentNode, btn);
      applyPeriod(trend, parseInt(btn.getAttribute("data-period"), 10) || 0);
      hide();
    } else if (btn.hasAttribute("data-toggle")) {
      var tok = btn.getAttribute("data-toggle");
      var off = (trend.getAttribute("data-off") || "").split(" ").filter(Boolean);
      var at = off.indexOf(tok);
      if (at >= 0) off.splice(at, 1); else off.push(tok);
      trend.setAttribute("data-off", off.join(" "));
      btn.setAttribute("aria-pressed", at >= 0 ? "true" : "false");
    }
  });

  // ---------- tendência: período ----------
  function fmt(v, digits, unit) {
    var s = v.toFixed(digits);
    if (s.indexOf(".") >= 0) s = s.replace(/0+$/, "").replace(/\.$/, "");
    if (s === "-0") s = "0";
    if (unit === "signed" && v > 0) s = "+" + s;
    if (unit === "percent") s += "%";
    else if (unit === "ms") s += " ms";
    else if (unit === "deg") s += "°";
    return s;
  }
  function niceTicks(lo, hi) {
    var raw = (hi - lo) / 5, step = 1;
    if (raw > 0 && isFinite(raw)) {
      var mag = Math.pow(10, Math.floor(Math.log10(raw))), n = raw / mag;
      step = (n <= 1 ? 1 : n <= 2 ? 2 : n <= 2.5 ? 2.5 : n <= 5 ? 5 : 10) * mag;
    }
    var first = Math.ceil(lo / step - 1e-9), out = [];
    for (var i = 0; i < 12; i++) {
      var t = (first + i) * step;
      if (t > hi + step * 1e-9) break;
      out.push(t);
    }
    return out;
  }
  function svgEl(name, attrs, text) {
    var el = document.createElementNS(NS, name);
    for (var k in attrs) if (attrs.hasOwnProperty(k)) el.setAttribute(k, attrs[k]);
    if (text != null) el.textContent = text;
    return el;
  }

  function relayout(svg, k) {
    var n = parseInt(svg.getAttribute("data-n"), 10) || 0;
    var a = k > 0 && k < n ? n - k : 0, m = n - a;
    var unit = svg.getAttribute("data-unit"), digits = parseInt(svg.getAttribute("data-digits"), 10) || 0;
    var zero = svg.getAttribute("data-zero") === "1", higher = svg.getAttribute("data-higher") === "1";
    var rolling = svg.hasAttribute("data-rolling"), vis = [];
    qsa(svg, ".ix-pt").forEach(function (c) {
      var i = parseInt(c.getAttribute("data-i"), 10);
      if (i >= a) {
        c.classList.remove("off");
        vis.push({ el: c, i: i, v: parseFloat(c.getAttribute("data-v")) });
      } else {
        c.classList.add("off");
      }
    });
    if (!vis.length) {
      // A métrica não tem ponto neste período: limpa linha, média, eixos e destaques do período anterior.
      svg.querySelector(".ix-line").setAttribute("points", "");
      svg.querySelector(".ix-ma").setAttribute("points", "");
      var av0 = svg.querySelector(".ix-avg");
      if (av0) av0.classList.add("off");
      var z0 = svg.querySelector(".ix-zero");
      if (z0) z0.classList.add("off");
      svg.querySelector(".ix-gl").textContent = "";
      svg.querySelector(".ix-xt").textContent = "";
      qsa(svg, ".ix-pt").forEach(function (c) { c.classList.remove("best", "worst"); });
      return;
    }
    var av1 = svg.querySelector(".ix-avg");
    if (av1 && !rolling) av1.classList.remove("off");
    var lo = Infinity, hi = -Infinity, sum = 0;
    vis.forEach(function (p) { lo = Math.min(lo, p.v); hi = Math.max(hi, p.v); sum += p.v; });
    if (zero) { lo = Math.min(lo, 0); hi = Math.max(hi, 0); }
    if (hi - lo < 1e-9) {
      var d = Math.max(Math.abs(hi) * 0.05, 0.5 * Math.pow(10, -digits));
      lo -= d; hi += d;
    }
    var pad = (hi - lo) * 0.08;
    lo -= pad; hi += pad;
    var pw = W - ML - MR, ph = H - MT - MB;
    function px(i) { return m <= 1 ? ML + pw / 2 : ML + (i - a) / (m - 1) * pw; }
    function py(v) { return MT + (hi - v) / (hi - lo) * ph; }
    var rad = vis.length > DENSE ? "2.6" : "3.5", line = [], ma = [], best = null, worst = null;
    vis.forEach(function (p) {
      var x = f1(px(p.i)), y = f1(py(p.v));
      p.el.setAttribute("cx", x);
      p.el.setAttribute("cy", y);
      p.el.setAttribute("r", rad);
      p.el.classList.remove("best", "worst");
      line.push(x + "," + y);
      if (p.el.hasAttribute("data-ma")) ma.push(x + "," + f1(py(parseFloat(p.el.getAttribute("data-ma")))));
      var b = higher ? p.v > (best ? best.v : -Infinity) : p.v < (best ? best.v : Infinity);
      if (!best || b) best = p;
      var w = higher ? p.v < (worst ? worst.v : Infinity) : p.v > (worst ? worst.v : -Infinity);
      if (!worst || w) worst = p;
    });
    if (best) best.el.classList.add("best");
    if (worst && worst !== best) worst.el.classList.add("worst");
    svg.querySelector(".ix-line").setAttribute("points", line.join(" "));
    svg.querySelector(".ix-ma").setAttribute("points", ma.join(" "));
    var avg = svg.querySelector(".ix-avg"), ay = f1(py(sum / vis.length));
    if (avg && !rolling) {
      avg.setAttribute("y1", ay);
      avg.setAttribute("y2", ay);
    }
    var z = svg.querySelector(".ix-zero");
    if (z) {
      z.setAttribute("y1", f1(py(0)));
      z.setAttribute("y2", f1(py(0)));
      z.classList.toggle("off", !(lo < 0 && hi > 0));
    }
    var gl = svg.querySelector(".ix-gl");
    gl.textContent = "";
    niceTicks(lo, hi).forEach(function (t) {
      var y = f1(py(t));
      gl.appendChild(svgEl("line", { x1: ML, x2: W - MR, y1: y, y2: y }));
      gl.appendChild(svgEl("text", { x: ML - 8, y: f1(py(t) + 4), "text-anchor": "end" }, fmt(t, digits, unit)));
    });
    var xt = svg.querySelector(".ix-xt");
    xt.textContent = "";
    var idx = [0];
    if (vis.length > 2) idx.push(Math.floor((vis.length - 1) / 2));
    if (vis.length > 1) idx.push(vis.length - 1);
    idx.forEach(function (j, q) {
      var p = vis[j];
      xt.appendChild(svgEl("text", {
        x: f1(px(p.i)), y: H - 8,
        "text-anchor": q === 0 ? "start" : (q === idx.length - 1 ? "end" : "middle")
      }, p.el.getAttribute("data-d") || ""));
    });
  }

  function applyPeriod(trend, k) {
    qsa(trend, ".ix-trend-svg").forEach(function (svg) { relayout(svg, k); });
    qsa(trend, ".ix-sums[data-sum]").forEach(function (s) {
      s.hidden = (parseInt(s.getAttribute("data-sum"), 10) || 0) !== k;
    });
  }

  // No celular o gráfico é mais largo que a tela: começa mostrando as partidas mais novas, que ficam à direita.
  function toEnd(scope) {
    qsa(scope, ".ix-scroll").forEach(function (s) { s.scrollLeft = s.scrollWidth; });
  }
  qsa(root, "[data-ctl]").forEach(function (c) { c.hidden = false; });
  toEnd(root);
  root.classList.add("is-js");
})();
