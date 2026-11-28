// Acme Reports fixture behaviour. ?delay=<seconds> sets how long a report "thinks" (default 8).
(function () {
  "use strict";
  var params = new URLSearchParams(location.search);
  var delay = parseFloat(params.get("delay") || "8") * 1000;
  function $(id) { return document.getElementById(id); }
  setTimeout(function () { $("welcome").hidden = false; }, 600);
  document.querySelector("[data-testid=new-report]").addEventListener("click", function () {
    $("ask").hidden = false;
    $("prompt").focus();
  });
  function run() {
    var q = $("prompt").value.trim();
    if (!q) return;
    $("result").hidden = false;
    $("thinking").hidden = false;
    $("answer").hidden = true;
    $("question").textContent = "“" + q + "”";
    setTimeout(function () { $("thinking").hidden = true; $("answer").hidden = false; draw(); }, delay);
  }
  document.querySelector("[data-testid=run]").addEventListener("click", run);
  $("prompt").addEventListener("keydown", function (e) { if (e.key === "Enter") run(); });
  function draw() {
    var data = [["North", 420], ["South", 310], ["East", 520], ["West", 380], ["Online", 610]];
    var svg = $("chart");
    var out = "";
    data.forEach(function (d, i) {
      var h = (d[1] / 640) * 200, x = 30 + i * 120, y = 220 - h;
      out += '<rect x="' + x + '" y="' + y + '" width="70" height="' + h + '" rx="8" fill="' + (i === 4 ? "#7c3aed" : "#a78bfa") + '">' +
        '<animate attributeName="height" from="0" to="' + h + '" dur=".6s" fill="freeze"/>' +
        '<animate attributeName="y" from="220" to="' + y + '" dur=".6s" fill="freeze"/></rect>' +
        '<text x="' + (x + 35) + '" y="245" text-anchor="middle" font-size="14" fill="#475569">' + d[0] + "</text>" +
        '<text x="' + (x + 35) + '" y="' + (y - 10) + '" text-anchor="middle" font-size="14" font-weight="700" fill="#0f172a">$' + d[1] + "k</text>";
    });
    svg.innerHTML = out;
  }
})();
