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

  document.addEventListener("click", function (ev) {
    var btn = ev.target.closest("button[data-copy]");
    if (!btn) return;
    var value = btn.getAttribute("data-copy") || "";
    var label = btn.textContent;
    var mark = function () {
      btn.textContent = "Copiado";
      window.setTimeout(function () { btn.textContent = label; }, 1600);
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
    };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(value).then(mark, legacy);
    } else {
      legacy();
    }
  });

  var filters = document.querySelector(".filters");
  if (!filters) return;
  var player = "";
  var tag = "";
  var none = document.getElementById("clips-none");
  function apply() {
    var shown = 0;
    Array.prototype.forEach.call(document.querySelectorAll(".clips .clip"), function (el) {
      var tags = (el.getAttribute("data-tags") || "").split(/\s+/);
      var ok = (!player || el.getAttribute("data-player") === player) && (!tag || tags.indexOf(tag) !== -1);
      el.hidden = !ok;
      if (!ok) {
        var video = el.querySelector("video");
        if (video) video.pause();
      } else {
        shown++;
      }
    });
    if (none) none.hidden = shown !== 0;
  }
  filters.addEventListener("click", function (ev) {
    var btn = ev.target.closest("button[data-value]");
    if (!btn || !filters.contains(btn)) return;
    Array.prototype.forEach.call(btn.parentNode.querySelectorAll("button"), function (b) {
      b.classList.remove("is-on");
    });
    btn.classList.add("is-on");
    if (btn.parentNode.getAttribute("data-filter") === "player") player = btn.getAttribute("data-value") || "";
    else tag = btn.getAttribute("data-value") || "";
    apply();
  });
})();
