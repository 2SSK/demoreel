// demoreel layout extraction: after final(), describe every visible box, text run, image, bullet and arrow on the
// slide in 1600x900 canvas units, so the deck can rebuild the slide as native, editable shapes.
(function () {
  "use strict";
  const canvas = document.getElementById("canvas");

  function rgba(c) {
    const m = /rgba?\(([^)]+)\)/.exec(c || "");
    if (!m) return null;
    const p = m[1].split(/[ ,/]+/).filter(Boolean).map(Number);
    const a = p.length > 3 ? p[3] : 1;
    if (a < 0.02) return null;
    const hex = p.slice(0, 3).map(function (v) { return Math.round(v).toString(16).padStart(2, "0"); }).join("");
    return { hex: hex, alpha: Math.round(a * 100) / 100 };
  }

  function visible(el, cs) {
    if (cs.display === "none" || cs.visibility === "hidden" || parseFloat(cs.opacity) < 0.05) return false;
    const r = el.getBoundingClientRect();
    return r.width > 0.5 && r.height > 0.5;
  }

  function centred(cs) {
    return (cs.display === "grid" || cs.display === "flex" || cs.display === "inline-flex") &&
      ((cs.placeItems || "").indexOf("center") >= 0 || cs.justifyContent === "center" || cs.alignItems === "center");
  }

  function extract() {
    const cr = canvas.getBoundingClientRect();
    const scale = cr.width / 1600;
    const rect = function (r) {
      return { x: (r.left - cr.left) / scale, y: (r.top - cr.top) / scale, w: r.width / scale, h: r.height / scale };
    };
    const shapes = [];
    const bg = rgba(getComputedStyle(canvas).backgroundColor);

    function textOf(el, cs) {
      let t = el.innerText || el.textContent || "";
      t = (cs.whiteSpace || "").indexOf("pre") === 0 ? t.replace(/\n+$/, "") : t.replace(/\s+\n/g, "\n").trim();
      if (cs.textTransform === "uppercase") t = t.toUpperCase();
      return t;
    }

    function walk(el) {
      const cs = getComputedStyle(el);
      if (!visible(el, cs)) return;
      const r = rect(el.getBoundingClientRect());
      const tag = el.tagName.toLowerCase();
      if (tag === "img") {
        shapes.push({ kind: "image", src: el.currentSrc || el.src, fit: cs.objectFit, nw: el.naturalWidth, nh: el.naturalHeight,
          x: r.x, y: r.y, w: r.w, h: r.h, radius: parseFloat(cs.borderTopLeftRadius) || 0 });
        return;
      }
      if (tag === "svg") {
        el.querySelectorAll("path.edge").forEach(function (p) {
          const d = p.getAttribute("d") || "";
          const n = d.match(/-?\d+(\.\d+)?/g);
          if (!n || n.length < 4) return;
          const pcs = getComputedStyle(p);
          const sr = el.getBoundingClientRect();
          const ox = (sr.left - cr.left) / scale, oy = (sr.top - cr.top) / scale;
          shapes.push({ kind: "line", x1: ox + +n[0], y1: oy + +n[1], x2: ox + +n[n.length - 2], y2: oy + +n[n.length - 1],
            color: rgba(pcs.stroke), width: parseFloat(pcs.strokeWidth) || 2, dash: (pcs.strokeDasharray || "none") !== "none", arrow: true });
        });
        el.querySelectorAll("text").forEach(function (t) {
          const tr = rect(t.getBoundingClientRect());
          const tcs = getComputedStyle(t);
          shapes.push({ kind: "text", text: t.textContent, x: tr.x - 40, y: tr.y, w: tr.w + 80, h: tr.h, size: parseFloat(tcs.fontSize),
            weight: 400, color: rgba(tcs.fill), align: "center", font: tcs.fontFamily, spacing: 0 });
        });
        return;
      }
      const fill = rgba(cs.backgroundColor);
      const bt = parseFloat(cs.borderTopWidth) || 0, bl = parseFloat(cs.borderLeftWidth) || 0;
      const br = parseFloat(cs.borderRightWidth) || 0, bb = parseFloat(cs.borderBottomWidth) || 0;
      const bc = rgba(cs.borderRightColor), btc = rgba(cs.borderTopColor), blc = rgba(cs.borderLeftColor);
      const side = Math.min(bl, br, bb); // a uniform outline is the thinnest of the sides
      const radius = parseFloat(cs.borderTopLeftRadius) || 0;
      if (fill || (side > 0 && bc)) {
        shapes.push({ kind: "box", x: r.x, y: r.y, w: r.w, h: r.h, fill: fill, line: side > 0 ? bc : null, lineWidth: side,
          radius: Math.min(radius, r.h / 2, r.w / 2), ellipse: radius >= Math.min(r.w, r.h) / 2 - 0.5 && Math.abs(r.w - r.h) < 2 });
      }
      if (bl > side + 1 && blc) {
        shapes.push({ kind: "box", x: r.x, y: r.y, w: bl, h: r.h, fill: blc, radius: 0 });
      }
      if (bt > side && btc) {
        if (cs.borderTopStyle === "dashed" || cs.borderTopStyle === "dotted") {
          shapes.push({ kind: "line", x1: r.x, y1: r.y, x2: r.x + r.w, y2: r.y, color: btc, width: bt, dash: true, arrow: false });
        } else {
          shapes.push({ kind: "box", x: r.x, y: r.y, w: r.w, h: bt, fill: btc, radius: 0 });
        }
      }
      const before = getComputedStyle(el, "::before");
      if (before && before.content && before.content !== "none" && rgba(before.backgroundColor)) {
        shapes.push({ kind: "box", x: r.x + (parseFloat(before.left) || 0), y: r.y + (parseFloat(before.top) || 0),
          w: parseFloat(before.width) || 0, h: parseFloat(before.height) || 0, fill: rgba(before.backgroundColor),
          radius: parseFloat(before.borderTopLeftRadius) || 0 });
      }
      const kids = Array.prototype.filter.call(el.children, function (c) { return getComputedStyle(c).display !== "none"; });
      const ownText = Array.prototype.some.call(el.childNodes, function (n) { return n.nodeType === 3 && n.textContent.trim(); });
      const inlineOnly = kids.every(function (c) { return getComputedStyle(c).display.indexOf("inline") === 0 && !c.children.length; });
      if (ownText && (kids.length === 0 || inlineOnly)) {
        const pl = parseFloat(cs.paddingLeft) || 0, pr = parseFloat(cs.paddingRight) || 0;
        const pt = parseFloat(cs.paddingTop) || 0, pb = parseFloat(cs.paddingBottom) || 0;
        const color = rgba(cs.color);
        shapes.push({ kind: "text", text: textOf(el, cs), x: r.x + pl, y: r.y + pt, w: r.w - pl - pr, h: r.h - pt - pb,
          size: parseFloat(cs.fontSize), weight: parseInt(cs.fontWeight, 10) || 400, color: color,
          align: cs.textAlign === "center" || centred(cs) ? "center" : (cs.textAlign === "right" || cs.textAlign === "end") ? "right" : "left",
          valign: centred(cs) ? "middle" : "top",
          font: cs.fontFamily, spacing: parseFloat(cs.letterSpacing) || 0, mono: /mono/i.test(cs.fontFamily),
          lineHeight: parseFloat(cs.lineHeight) || 0 });
        return;
      }
      for (const c of el.children) walk(c);
    }
    for (const c of canvas.children) walk(c);
    return { width: 1600, height: 900, background: bg, shapes: shapes };
  }

  window.__demoreelExtract = extract;
})();
