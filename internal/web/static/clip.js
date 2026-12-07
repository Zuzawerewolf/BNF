(function () {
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
})();
