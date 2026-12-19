(function () {
  var row = document.querySelector(".clip-row");
  var videos = row ? Array.prototype.slice.call(row.querySelectorAll("video[data-reel]")) : [];
  var cursor = 0;
  var timer = 0;
  var seen = true;
  var wide = window.matchMedia("(min-width: 760px)");
  var motion = window.matchMedia("(prefers-reduced-motion: reduce)");

  function size() {
    return wide.matches ? 2 : 1;
  }
  function park(v) {
    v.parentNode.classList.remove("is-on");
    if (!v.getAttribute("src")) return;
    v.pause();
    v.removeAttribute("src");
    v.load();
  }
  function roll(v) {
    var url = v.getAttribute("data-reel") || "";
    v.parentNode.classList.add("is-on");
    if (v.getAttribute("src") !== url) v.src = url;
    var play = v.play();
    if (play && play.catch) play.catch(function () {});
  }
  function rest() {
    window.clearTimeout(timer);
    videos.forEach(function (v) { v.pause(); });
  }
  function show() {
    if (!videos.length || motion.matches || !seen) return;
    var n = size();
    if (n > videos.length) n = videos.length;
    var on = {};
    var i;
    for (i = 0; i < n; i++) on[(cursor + i) % videos.length] = true;
    videos.forEach(function (v, index) {
      if (on[index]) roll(v);
      else park(v);
    });
    row.classList.add("is-reel");
    window.clearTimeout(timer);
    if (videos.length > n) {
      timer = window.setTimeout(function () {
        cursor = (cursor + n) % videos.length;
        show();
      }, 16000);
    }
  }
  if (row && videos.length && !motion.matches) {
    if ("IntersectionObserver" in window) {
      seen = false;
      new IntersectionObserver(function (entries) {
        seen = entries.some(function (e) { return e.isIntersecting; });
        if (seen) show();
        else rest();
      }, { threshold: 0.35 }).observe(row);
    } else {
      show();
    }
    if (wide.addEventListener) {
      wide.addEventListener("change", function () {
        cursor = 0;
        if (seen) show();
      });
    }
  }

  function all(sel, root) {
    return Array.prototype.slice.call((root || document).querySelectorAll(sel));
  }

  // Aviso para leitor de tela (copiou, não deu certo...).
  var live = null;
  function say(msg) {
    if (!live) {
      live = document.createElement("div");
      live.className = "sr-live";
      live.setAttribute("role", "status");
      live.setAttribute("aria-live", "polite");
      document.body.appendChild(live);
    }
    live.textContent = "";
    window.setTimeout(function () { live.textContent = msg; }, 40);
  }

  // Copiar link e copiar vídeo.
  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("button[data-copy]");
    if (!btn) return;
    var value = btn.getAttribute("data-copy") || "";
    var lbl = btn.querySelector(".lbl") || btn;
    if (!btn.hasAttribute("data-label")) btn.setAttribute("data-label", lbl.textContent);
    var label = btn.getAttribute("data-label");
    var mark = function () {
      lbl.textContent = "Copiado!";
      btn.classList.add("is-done");
      say("Copiado.");
      window.clearTimeout(btn.copyTimer);
      btn.copyTimer = window.setTimeout(function () {
        lbl.textContent = label;
        btn.classList.remove("is-done");
      }, 1800);
    };
    var legacy = function () {
      var input = document.createElement("textarea");
      input.value = value;
      input.setAttribute("readonly", "");
      input.style.position = "fixed";
      input.style.left = "-9999px";
      document.body.appendChild(input);
      input.select();
      var done = false;
      try { done = document.execCommand("copy"); } catch (e) { done = false; }
      document.body.removeChild(input);
      if (done) mark();
      else say("Não deu para copiar. Tenta de novo.");
    };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(value).then(mark, legacy);
    } else {
      legacy();
    }
  });

  // Compartilhar e tela cheia só aparecem onde o navegador sabe fazer.
  var canShare = !!navigator.share;
  var fsOK = !!(document.fullscreenEnabled || document.webkitFullscreenEnabled || (window.HTMLVideoElement && HTMLVideoElement.prototype.webkitEnterFullscreen));
  all("[data-share]").forEach(function (b) { if (canShare) b.hidden = false; });
  all("[data-full]").forEach(function (b) { if (fsOK) b.hidden = false; });
  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("button[data-share]");
    if (!btn || !navigator.share) return;
    var p = navigator.share({
      title: "Bad News Furs",
      text: btn.getAttribute("data-share-text") || "",
      url: btn.getAttribute("data-share-url") || ""
    });
    if (p && p.catch) p.catch(function () {});
  });

  // Menu "mais ações": fecha ao clicar fora, com Esc (devolvendo o foco) e depois de escolher uma ação.
  function closeMenus(except) {
    all("details.more-acts[open]").forEach(function (d) { if (d !== except) d.open = false; });
  }
  document.addEventListener("click", function (ev) {
    var inside = ev.target.closest && ev.target.closest("details.more-acts");
    closeMenus(inside);
    var item = inside && ev.target.closest(".more-pop .act");
    if (item && inside.open) {
      // "Copiado!" ainda aparece por um instante antes de o menu fechar.
      window.setTimeout(function () { inside.open = false; }, item.hasAttribute("data-copy") ? 900 : 0);
    }
  });
  document.addEventListener("keydown", function (ev) {
    if (ev.key !== "Escape") return;
    var open = document.querySelector("details.more-acts[open]");
    if (!open) return;
    open.open = false;
    var sm = open.querySelector("summary");
    if (sm) sm.focus();
  });

  // Vídeo: só carrega no clique, e um de cada vez.
  function start(card) {
    var v = card && card.querySelector("video");
    if (!v) return null;
    if (card.classList.contains("is-err")) v.load();
    card.classList.remove("is-err");
    var oops = card.querySelector(".oops");
    if (oops) oops.hidden = true;
    card.classList.add("is-playing");
    v.controls = true;
    var pr = v.play();
    if (pr && pr.catch) pr.catch(function () {});
    try { v.focus({ preventScroll: true }); } catch (e) { v.focus(); }
    return v;
  }
  all(".clip .play").forEach(function (a) { a.setAttribute("role", "button"); });
  document.addEventListener("click", function (ev) {
    var a = ev.target.closest(".clip .play");
    if (!a) return;
    ev.preventDefault();
    start(a.closest(".clip"));
  });
  document.addEventListener("keydown", function (ev) {
    if (ev.key !== " " && ev.key !== "Spacebar") return;
    var a = ev.target.closest && ev.target.closest(".clip .play");
    if (!a) return;
    ev.preventDefault();
    start(a.closest(".clip"));
  });
  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("button[data-full]");
    if (!btn) return;
    var v = start(btn.closest(".clip"));
    if (!v) return;
    var go = v.requestFullscreen || v.webkitRequestFullscreen || v.webkitEnterFullscreen;
    if (!go) return;
    try {
      var r = go.call(v);
      if (r && r.catch) r.catch(function () {});
    } catch (e) { /* o navegador não deixou */ }
  });
  // Conta uma view por clip e por visita à página. O servidor ainda ignora o mesmo endereço por 6 horas.
  var counted = {};
  function countView(card) {
    var key = card && card.getAttribute("data-ckey");
    if (!key || counted[key]) return;
    counted[key] = true;
    var url = "/v/" + encodeURIComponent(key);
    var sent = false;
    try { sent = navigator.sendBeacon && navigator.sendBeacon(url); } catch (e) { sent = false; }
    if (!sent && window.fetch) fetch(url, { method: "POST", keepalive: true }).catch(function () {});
    all('[data-ckey="' + key + '"] .sv').forEach(function (el) {
      var n = (parseInt(el.getAttribute("data-n"), 10) || 0) + 1;
      el.setAttribute("data-n", String(n));
      el.textContent = el.textContent.replace(/^\d+ views?/, n + (n === 1 ? " view" : " views"));
    });
  }
  document.addEventListener("play", function (ev) {
    var t = ev.target;
    if (!t || t.tagName !== "VIDEO") return;
    all(".clip video").forEach(function (v) {
      if (v !== t && !v.paused) v.pause();
    });
    countView(t.closest("[data-ckey]"));
  }, true);
  document.addEventListener("click", function (ev) {
    var a = ev.target.closest(".clip.link .link-shot");
    if (a) countView(a.closest("[data-ckey]"));
  });
  document.addEventListener("ended", function (ev) {
    var t = ev.target;
    if (!t || t.tagName !== "VIDEO") return;
    var card = t.closest(".clip");
    if (!card) return;
    card.classList.remove("is-playing");
    t.controls = false;
  }, true);
  document.addEventListener("error", function (ev) {
    var t = ev.target;
    if (!t || (t.tagName !== "VIDEO" && t.tagName !== "SOURCE")) return;
    var card = t.closest(".clip");
    if (!card) return;
    card.classList.remove("is-playing");
    card.classList.add("is-err");
    var v = card.querySelector("video");
    if (v) v.controls = false;
    var oops = card.querySelector(".oops");
    if (oops) oops.hidden = false;
  }, true);

  // Formulário de envio (/enviar): confere antes de subir e trava o botão durante o envio.
  var form = document.querySelector("form[data-upload]");
  if (form) {
    var file = form.querySelector("input[type=file]");
    var link = form.querySelector("input[name=link]");
    var err = document.getElementById("upload-err");
    var fail = function (msg) {
      err.textContent = msg;
      err.hidden = false;
    };
    form.addEventListener("submit", function (ev) {
      err.hidden = true;
      var f = file && file.files && file.files[0];
      var max = parseInt(file.getAttribute("data-max") || "0", 10);
      if (!f && !(link && link.value.trim())) {
        ev.preventDefault();
        fail(form.getAttribute("data-empty") || "Escolhe um vídeo ou cola um link.");
        return;
      }
      if (f && max && f.size > max) {
        ev.preventDefault();
        fail(file.getAttribute("data-big") || "Esse vídeo passa de 90 MB. Corta um pedaço ou sobe no YouTube e manda o link.");
        return;
      }
      var btn = form.querySelector("button[type=submit]");
      if (btn) {
        btn.disabled = true;
        btn.textContent = f ? form.getAttribute("data-sending") || "Enviando o vídeo… não fecha a página" : "Enviando…";
      }
    });
  }

  // Filtros, busca e ordem da página de clips. O estado vai para a URL (?quem=&jogada=&busca=&ordem=).
  var ui = document.querySelector("[data-clips-ui]");
  var grid = ui && ui.querySelector("[data-clips]");
  if (!grid) return;
  var groups = {};
  all(".chips[data-filter]", ui).forEach(function (g) { groups[g.getAttribute("data-filter")] = g; });
  var sortEl = document.getElementById("clips-sort");
  var countEl = document.getElementById("clips-count");
  var none = document.getElementById("clips-none");
  var barClear = ui.querySelector(".fbar [data-clear]");
  var search = document.getElementById("clip-q");
  function words(el, sel) {
    var n = el.querySelector(sel);
    return n ? n.textContent || "" : "";
  }
  var cards = all(".clip", grid).map(function (el, i) {
    var tags = (el.getAttribute("data-tags") || "").split(/\s+/).filter(Boolean);
    return {
      el: el,
      pos: i,
      player: el.getAttribute("data-player") || "",
      tags: tags,
      // a busca olha o nick, o título e as jogadas do card
      text: (words(el, ".by-t") + " " + words(el, ".ttl") + " " + tags.join(" ")).toLowerCase().replace(/\s+/g, " "),
      ts: +el.getAttribute("data-ts") || 0,
      dur: +el.getAttribute("data-dur") || 0,
      views: +el.getAttribute("data-views") || 0
    };
  });
  var total = cards.length;
  var state = { player: "", tag: "", sort: "", q: "" };
  var sorts = { recentes: "ts", longos: "dur", vistos: "views" };

  function found(c) {
    var ws = state.q.split(/\s+/).filter(Boolean);
    for (var i = 0; i < ws.length; i++) {
      if (c.text.indexOf(ws[i]) === -1) return false;
    }
    return true;
  }
  function matches(c, player, tag) {
    return (!player || c.player === player) && (!tag || c.tags.indexOf(tag) !== -1) && found(c);
  }
  function paint(key, group) {
    if (!group) return;
    var other = key === "player" ? state.tag : state.player;
    all("button[data-value]", group).forEach(function (b) {
      var val = b.getAttribute("data-value") || "";
      var n = cards.filter(function (c) {
        return key === "player" ? matches(c, val, other) : matches(c, other, val);
      }).length;
      var on = state[key] === val;
      b.classList.toggle("is-on", on);
      b.setAttribute("aria-pressed", on ? "true" : "false");
      b.disabled = n === 0 && !on;
      var num = b.querySelector(".n");
      if (num) num.textContent = n;
      if (on && val && group.scrollWidth > group.clientWidth) {
        // no celular a fila rola de lado: deixa o chip ativo à vista
        var left = b.offsetLeft - 16;
        var right = b.offsetLeft + b.offsetWidth + 16 - group.clientWidth;
        if (left < group.scrollLeft) group.scrollLeft = left;
        else if (right > group.scrollLeft) group.scrollLeft = right;
      }
    });
  }
  function write() {
    var q = [];
    if (state.player) q.push("quem=" + encodeURIComponent(state.player));
    if (state.tag) q.push("jogada=" + encodeURIComponent(state.tag));
    if (state.q) q.push("busca=" + encodeURIComponent(state.q));
    if (state.sort) q.push("ordem=" + encodeURIComponent(state.sort));
    try {
      history.replaceState(null, "", location.pathname + (q.length ? "?" + q.join("&") : "") + location.hash);
    } catch (e) { /* sem history, segue sem URL */ }
  }
  // A grade abre com PAGE clipes e o "Mostrar mais" vai abrindo de PAGE em PAGE.
  // Filtro, busca e ordem valem para todos; só o que aparece é que é cortado.
  var PAGE = 24;
  var limit = PAGE;
  var pin = null;
  var moreBtn = ui.querySelector("[data-more]");
  function apply(announce) {
    var key = sorts[state.sort];
    var list = cards.slice().sort(function (a, b) {
      if (key && b[key] !== a[key]) return b[key] - a[key];
      return a.pos - b.pos;
    });
    var matched = 0;
    var shown = 0;
    list.forEach(function (c) {
      var ok = matches(c, state.player, state.tag);
      if (ok) matched++;
      var vis = ok && (matched <= limit || c.el === pin);
      c.el.hidden = !vis;
      var v = c.el.querySelector("video");
      if (vis) {
        shown++;
        if (v && !v.getAttribute("poster") && v.getAttribute("data-poster")) v.setAttribute("poster", v.getAttribute("data-poster"));
      } else if (v && !v.paused) {
        v.pause();
      }
      grid.appendChild(c.el);
    });
    if (moreBtn) {
      var rest = matched - shown;
      moreBtn.hidden = rest <= 0;
      moreBtn.textContent = "Mostrar mais " + Math.min(PAGE, rest) + " (faltam " + rest + ")";
    }
    paint("player", groups.player);
    paint("tag", groups.tag);
    if (sortEl) sortEl.value = state.sort;
    var filtered = !!(state.player || state.tag || state.q);
    if (barClear) barClear.hidden = !filtered;
    if (none) none.hidden = matched !== 0;
    grid.hidden = matched === 0;
    if (countEl) {
      // Conta o que está na tela de verdade: a grade abre com PAGE e o resto vem no "Mostrar mais".
      var txt = "Mostrando <b>" + shown + "</b> de " + matched + (matched === 1 ? " clipe" : " clipes");
      if (filtered && matched !== total) txt += " · " + total + " no total";
      countEl.innerHTML = txt;
    }
    write();
  }
  function reset() {
    limit = PAGE;
    pin = null;
    state.player = "";
    state.tag = "";
    state.sort = "";
    state.q = "";
    if (search) search.value = "";
  }
  function known(key, val) {
    var g = groups[key];
    if (!val || !g) return "";
    return all("button[data-value]", g).some(function (b) { return b.getAttribute("data-value") === val; }) ? val : "";
  }
  function targetCard() {
    var id = location.hash.slice(1);
    if (!id) return null;
    try { id = decodeURIComponent(id); } catch (e) { /* usa como veio */ }
    var el = document.getElementById(id);
    return el && grid.contains(el) ? el : null;
  }
  function reveal() {
    var el = targetCard();
    if (!el) return;
    if (el.hidden) {
      var c = cards.filter(function (x) { return x.el === el; })[0];
      if (c && !matches(c, state.player, state.tag)) reset();
      pin = el;
      apply();
    }
    el.scrollIntoView();
  }
  if (moreBtn) {
    moreBtn.addEventListener("click", function () {
      limit += PAGE;
      apply();
    });
  }

  ui.addEventListener("click", function (ev) {
    var clear = ev.target.closest("[data-clear]");
    if (clear) {
      reset();
      apply();
      say("Filtros limpos.");
      var first = ui.querySelector(".chips button") || sortEl;
      if (first) first.focus();
      return;
    }
    var btn = ev.target.closest(".chips button[data-value]");
    if (!btn || btn.disabled) return;
    var key = btn.parentNode.getAttribute("data-filter") === "player" ? "player" : "tag";
    var val = btn.getAttribute("data-value") || "";
    state[key] = state[key] === val ? "" : val;
    limit = PAGE;
    pin = null;
    apply();
  });
  if (search) {
    search.addEventListener("input", function () {
      state.q = search.value.trim().toLowerCase();
      limit = PAGE;
      pin = null;
      apply();
    });
  }
  if (sortEl) {
    sortEl.addEventListener("change", function () {
      state.sort = sorts[sortEl.value] ? sortEl.value : "";
      limit = PAGE;
      pin = null;
      apply();
    });
  }

  var q = new URLSearchParams(location.search);
  state.player = known("player", q.get("quem"));
  state.tag = known("tag", q.get("jogada"));
  state.sort = sorts[q.get("ordem")] ? q.get("ordem") : "";
  state.q = (q.get("busca") || "").trim().toLowerCase().slice(0, 80);
  if (search) search.value = state.q;
  apply();
  reveal();
  window.addEventListener("hashchange", reveal);
  // Clicar de novo no link do clip que já está na barra não dispara hashchange.
  document.addEventListener("click", function (ev) {
    var a = ev.target.closest('a[href^="#c-"], a[href^="#m-"]');
    if (a && a.getAttribute("href") === location.hash) {
      ev.preventDefault();
      reveal();
    }
  });
})();

// Fun facts da home: um por vez, o botão passa para o próximo e volta ao primeiro no fim.
(function () {
  var box = document.querySelector("[data-facts]");
  if (!box) return;
  var items = Array.prototype.slice.call(box.querySelectorAll("[data-fact]"));
  var next = box.querySelector("[data-fact-next]");
  var count = box.querySelector("[data-fact-n]");
  if (!next || items.length < 2) return;
  var at = 0;
  next.hidden = false;
  if (count) count.hidden = false;
  next.addEventListener("click", function () {
    items[at].hidden = true;
    at = (at + 1) % items.length;
    items[at].hidden = false;
    if (count) count.textContent = at + 1 + " de " + items.length;
  });
})();


// /lances: a barra de cada lance na fila anda sozinha, lendo /api/lances a cada 5 s. Quando o
// clipe fica pronto, a barra vira o link do clipe.
(function () {
  var root = document.querySelector("[data-lances]");
  if (!root || !window.fetch) return;
  function row(key) {
    var items = root.querySelectorAll("li[data-key]");
    for (var i = 0; i < items.length; i++) if (items[i].getAttribute("data-key") === key) return items[i];
    return null;
  }
  function tick() {
    if (document.hidden) return;
    fetch("/api/lances", { cache: "no-store" }).then(function (r) { return r.json(); }).then(function (d) {
      (d.jobs || []).forEach(function (j) {
        var li = row(j.key);
        var bar = li && li.querySelector(".lance-bar");
        if (!bar) return;
        var label = j.note ? "na fila · " + j.note : j.stage ? j.stage + " · uns " + j.mins + " min" : j.pos + "º na fila · uns " + j.mins + " min";
        bar.querySelector("i").style.width = (j.pct || 0) + "%";
        bar.querySelector("em").textContent = label + (j.stage ? " · " + j.pct + "%" : "");
        bar.setAttribute("aria-valuenow", String(j.pct || 0));
      });
      Object.keys(d.done || {}).forEach(function (key) {
        var li = row(key);
        var bar = li && li.querySelector(".lance-bar");
        if (!bar) return;
        var a = document.createElement("a");
        a.className = "act";
        a.href = d.done[key];
        a.textContent = "Ver o clipe";
        bar.replaceWith(a);
        li.classList.remove("waiting");
      });
    }).catch(function () {});
  }
  if (root.querySelector(".lance-bar")) {
    tick();
    setInterval(tick, 5000);
  }
})();

// /partidas: filtra e ordena a lista que veio pronta do servidor. O estado vai no endereço
// (#p=...&m=...), para dar pra mandar o link de um filtro.
(function () {
  var form = document.querySelector("[data-pfilter]");
  var list = document.querySelector("[data-plist]");
  if (!form || !list) return;
  var rows = Array.prototype.slice.call(list.children);
  var count = form.querySelector("[data-pcount]");
  var moreBtn = document.querySelector("[data-pmore]");
  var empty = document.querySelector("[data-pempty]");
  var PAGE = 40;
  var shown = PAGE;
  rows.forEach(function (li, i) { li._i = i; });

  function state() {
    var st = {};
    Array.prototype.forEach.call(form.elements, function (el) {
      if (!el.name) return;
      if (el.type === "checkbox") { if (el.checked) st[el.name] = "1"; }
      else if (el.value) st[el.name] = el.value;
    });
    return st;
  }
  function apply(keepPage) {
    var st = state();
    if (!keepPage) shown = PAGE;
    var now = Date.now() / 1000;
    var ok = rows.filter(function (li) {
      var d = li.dataset;
      if (st.p && (" " + d.p + " ").indexOf(" " + st.p + " ") < 0) return false;
      if (st.m && d.m !== st.m) return false;
      if (st.map && d.map !== st.map) return false;
      if (st.r && d.r !== st.r) return false;
      if (st.d && now - Number(d.at) > Number(st.d) * 86400) return false;
      if (st.big && !d.big) return false;
      if (st.lances && !d.lances) return false;
      return true;
    });
    var key = { best: "best", kills: "kills", close: "close" }[st.o];
    ok.sort(function (a, b) {
      if (key === "close") return Number(a.dataset.close) - Number(b.dataset.close) || a._i - b._i;
      if (key) return Number(b.dataset[key]) - Number(a.dataset[key]) || a._i - b._i;
      return a._i - b._i;
    });
    rows.forEach(function (li) { li.hidden = true; });
    ok.forEach(function (li, i) {
      list.appendChild(li);
      li.hidden = i >= shown;
    });
    count.textContent = ok.length === 1 ? "1 partida" : ok.length + " partidas";
    if (moreBtn) moreBtn.hidden = ok.length <= shown;
    if (empty) empty.hidden = ok.length > 0;
    var hash = new URLSearchParams(st).toString();
    history.replaceState(null, "", hash ? "#" + hash : location.pathname);
  }
  // Abre com o filtro do endereço.
  var from = new URLSearchParams(location.hash.slice(1));
  from.forEach(function (v, k) {
    var el = form.elements[k];
    if (!el) return;
    if (el.type === "checkbox") el.checked = v === "1";
    else el.value = v;
  });
  form.addEventListener("change", function () { apply(false); });
  form.addEventListener("submit", function (e) { e.preventDefault(); });
  if (moreBtn) moreBtn.addEventListener("click", function () { shown += PAGE; apply(true); });
  apply(false);
})();
