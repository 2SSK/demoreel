// demoreel slide runtime: every animation is paused and driven by seek(t) so capture is frame-exact.
(function () {
  "use strict";
  const cfg = window.__demoreelCfg || { delay: 0.4, narration: 5, width: 1600, height: 900 };
  const canvas = document.getElementById("canvas");
  const scale = Math.min(cfg.width / 1600, cfg.height / 900);
  canvas.style.transform = "scale(" + scale + ")";
  canvas.style.left = (cfg.width - 1600 * scale) / 2 + "px";
  canvas.style.top = (cfg.height - 900 * scale) / 2 + "px";

  // Author markup (html layout) uses data-at as a fraction of the narration; convert to seconds.
  document.querySelectorAll("[data-at]").forEach(function (el) {
    const f = parseFloat(el.dataset.at);
    if (!isNaN(f)) el.dataset.t = String(cfg.delay + f * cfg.narration);
  });

  const reveals = [];
  document.querySelectorAll("[data-t]").forEach(function (el) {
    const t = parseFloat(el.dataset.t) * 1000;
    const pop = el.classList.contains("pop");
    const kf = pop
      ? [{ opacity: 0, transform: "scale(.92)" }, { opacity: 1, transform: "none" }]
      : [{ opacity: 0, transform: "translateY(18px)" }, { opacity: 1, transform: "none" }];
    const a = el.animate(kf, { duration: 700, delay: t, fill: "both", easing: pop ? "cubic-bezier(.2,.8,.2,1)" : "ease" });
    a.pause();
    reveals.push(a);
  });

  const counters = Array.prototype.slice.call(document.querySelectorAll("[data-count]")).map(function (el) {
    return { el: el, to: parseFloat(el.dataset.count), dec: parseInt(el.dataset.dec || "0", 10),
      pre: el.dataset.prefix || "", suf: el.dataset.suffix || "", t: parseFloat(el.dataset.countT || "0") };
  });

  function fmt(c, v) {
    return c.pre + v.toLocaleString("en-US", { minimumFractionDigits: c.dec, maximumFractionDigits: c.dec }) + c.suf;
  }

  // seek sets every animation to time t (seconds) and returns a signature that changes whenever the picture can.
  function seek(t) {
    const ms = t * 1000;
    const sig = [];
    document.getAnimations().forEach(function (a) {
      a.pause();
      a.currentTime = ms;
      const ct = a.effect ? a.effect.getComputedTiming() : null;
      if (!ct) return;
      if (ct.activeDuration === Infinity) sig.push("inf" + ms);
      else sig.push(ct.progress === null ? "n" : ct.progress.toFixed(4) + ":" + ct.currentIteration);
    });
    counters.forEach(function (c) {
      const p = Math.min(Math.max((t - c.t) / 0.8, 0), 1);
      const e = 1 - Math.pow(1 - p, 3);
      c.el.textContent = fmt(c, c.to * e);
      sig.push(p.toFixed(4));
    });
    return sig.join("|");
  }

  function final() {
    seek(100000);
  }

  // overflow lists named elements that stick out of the safe area.
  function overflow() {
    const out = [];
    const stage = document.querySelector(".stage");
    if (!stage) return out;
    const sb = stage.getBoundingClientRect();
    const s = scale;
    const limit = { right: sb.right - 90 * s + 2, bottom: sb.bottom - 70 * s + 2 };
    document.querySelectorAll("[data-name]").forEach(function (el) {
      const r = el.getBoundingClientRect();
      if (r.width === 0 && r.height === 0) return;
      if (r.right > limit.right || r.bottom > limit.bottom) out.push(el.dataset.name);
    });
    return out;
  }

  window.__demoreel = { seek: seek, final: final, overflow: overflow, ready: true };
  seek(0);
})();
