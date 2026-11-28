// demoreel page helpers, injected into every frame before the page's own scripts:
//   __demoreelFind(spec)  find one visible element by testId, role+name, text, label or selector
//   __demoreelCursor      a visible cursor overlay (top frame only) with click ripples and highlight rings
(function () {
  "use strict";
  if (window.__demoreelFind) return;

  function norm(s) { return (s || "").replace(/\s+/g, " ").trim(); }

  function pattern(str) {
    const m = /^\/(.*)\/([a-z]*)$/.exec(str || "");
    if (m) { try { return { re: new RegExp(m[1], m[2]) }; } catch (e) { /* fall through to text */ } }
    return { s: norm(str).toLowerCase() };
  }

  // score: 2 exact, 1 contains, 0 no match
  function score(text, p, exact) {
    const t = norm(text);
    if (p.re) return p.re.test(t) ? 2 : 0;
    const l = t.toLowerCase();
    if (l === p.s) return 2;
    if (!exact && l.indexOf(p.s) >= 0) return 1;
    return 0;
  }

  function visible(el) {
    if (!el || !el.isConnected) return false;
    const r = el.getBoundingClientRect();
    if (r.width < 1 || r.height < 1) return false;
    if (el.checkVisibility && !el.checkVisibility({ opacityProperty: true, visibilityProperty: true })) return false;
    const cs = getComputedStyle(el);
    return cs.visibility !== "hidden" && cs.display !== "none";
  }

  const inputRoles = { button: "button", submit: "button", reset: "button", image: "button", checkbox: "checkbox",
    radio: "radio", range: "slider", search: "searchbox", email: "textbox", tel: "textbox", text: "textbox",
    url: "textbox", password: "textbox", number: "spinbutton" };

  function role(el) {
    const explicit = el.getAttribute("role");
    if (explicit) return explicit.split(" ")[0];
    const tag = el.tagName.toLowerCase();
    switch (tag) {
      case "button": case "summary": return "button";
      case "a": return el.hasAttribute("href") ? "link" : "";
      case "input": return inputRoles[(el.getAttribute("type") || "text").toLowerCase()] || "textbox";
      case "textarea": return "textbox";
      case "select": return el.multiple ? "listbox" : "combobox";
      case "option": return "option";
      case "h1": case "h2": case "h3": case "h4": case "h5": case "h6": return "heading";
      case "img": return "img";
      case "li": return "listitem";
      case "nav": return "navigation";
      case "dialog": return "dialog";
      case "table": return "table";
      case "tr": return "row";
      case "td": return "cell";
      case "th": return "columnheader";
      case "form": return "form";
    }
    if (el.isContentEditable) return "textbox";
    return "";
  }

  function labelText(el) {
    if (el.labels && el.labels.length) return Array.prototype.map.call(el.labels, function (l) { return l.innerText; }).join(" ");
    return "";
  }

  function name(el) {
    const aria = el.getAttribute("aria-label");
    if (aria) return aria;
    const by = el.getAttribute("aria-labelledby");
    if (by) return by.split(/\s+/).map(function (id) { const n = document.getElementById(id); return n ? n.innerText : ""; }).join(" ");
    const lt = labelText(el);
    if (lt) return lt;
    const tag = el.tagName.toLowerCase();
    if (tag === "input" || tag === "textarea") {
      const t = (el.getAttribute("type") || "").toLowerCase();
      if (t === "submit" || t === "button" || t === "reset") return el.value;
      return el.getAttribute("placeholder") || el.getAttribute("title") || "";
    }
    if (tag === "img") return el.getAttribute("alt") || el.getAttribute("title") || "";
    return el.innerText || el.textContent || el.getAttribute("title") || "";
  }

  function all() { return Array.prototype.slice.call(document.querySelectorAll("body *")); }

  function candidates(s) {
    if (s.testId) return Array.prototype.slice.call(document.querySelectorAll(
      '[data-testid="' + CSS.escape(s.testId) + '"],[data-test-id="' + CSS.escape(s.testId) + '"]'));
    if (s.selector) return Array.prototype.slice.call(document.querySelectorAll(s.selector));
    if (s.role) {
      const p = s.name ? pattern(s.name) : null;
      const out = [];
      all().forEach(function (el) {
        if (role(el) !== s.role) return;
        const sc = p ? score(name(el), p, s.exact) : 2;
        if (sc) out.push({ el: el, sc: sc });
      });
      return ranked(out);
    }
    if (s.label) {
      const p = pattern(s.label);
      const out = [];
      document.querySelectorAll("input,textarea,select,[contenteditable=true],[role=textbox],[role=combobox]").forEach(function (el) {
        const sc = Math.max(score(labelText(el), p, s.exact), score(el.getAttribute("aria-label") || "", p, s.exact),
          score(el.getAttribute("placeholder") || "", p, s.exact));
        if (sc) out.push({ el: el, sc: sc });
      });
      return ranked(out);
    }
    if (s.text) {
      const p = pattern(s.text);
      const out = [];
      all().forEach(function (el) {
        const tag = el.tagName;
        if (tag === "SCRIPT" || tag === "STYLE" || tag === "NOSCRIPT" || el.id === "__demoreel-cursor") return;
        const sc = score(el.innerText || "", p, s.exact);
        if (!sc) return;
        // keep the innermost matching element
        const child = Array.prototype.some.call(el.children, function (c) { return score(c.innerText || "", p, s.exact) > 0; });
        if (!child) out.push({ el: el, sc: sc });
      });
      return ranked(out);
    }
    return [];
  }

  function ranked(list) {
    list.sort(function (a, b) { return b.sc - a.sc; });
    return list.map(function (x) { return x.el; });
  }

  // Returns the nth visible match, or null.
  window.__demoreelFind = function (s) {
    let n = s.nth || 0;
    const list = candidates(s);
    for (let i = 0; i < list.length; i++) {
      if (visible(list[i])) { if (n === 0) return list[i]; n--; }
    }
    return null;
  };

  // The scrollable element under the viewport centre (or the document).
  window.__demoreelScroller = function () {
    let el = document.elementFromPoint(innerWidth / 2, innerHeight / 2);
    while (el && el !== document.body && el !== document.documentElement) {
      const cs = getComputedStyle(el);
      if (/(auto|scroll)/.test(cs.overflowY) && el.scrollHeight > el.clientHeight + 4) return el;
      el = el.parentElement;
    }
    return document.scrollingElement || document.documentElement;
  };

  if (window !== window.top) return;

  // ---- cursor overlay (top frame only) ----
  const SVG = '<svg width="28" height="28" viewBox="0 0 28 28" xmlns="http://www.w3.org/2000/svg">' +
    '<path d="M5 3 L5 22 L10 17.5 L13.5 25 L17 23.5 L13.6 16.2 L20 16 Z" fill="#fff" stroke="#0f172a" stroke-width="1.6" stroke-linejoin="round"/></svg>';
  let layer, cursor, x = -100, y = -100;

  function ensure() {
    if (layer && layer.isConnected) return;
    const root = document.documentElement;
    if (!root) return;
    layer = document.createElement("div");
    layer.id = "__demoreel-cursor";
    layer.setAttribute("aria-hidden", "true");
    layer.style.cssText = "position:fixed;inset:0;pointer-events:none;z-index:2147483647;overflow:hidden";
    cursor = document.createElement("div");
    cursor.innerHTML = SVG;
    cursor.style.cssText = "position:absolute;left:0;top:0;width:28px;height:28px;filter:drop-shadow(0 2px 3px rgba(0,0,0,.35));" +
      "transform:translate(" + x + "px," + y + "px);transition:transform 0ms cubic-bezier(.2,.7,.25,1);display:none";
    layer.appendChild(cursor);
    const style = document.createElement("style");
    style.textContent = "@keyframes __drRipple{from{transform:translate(-50%,-50%) scale(.2);opacity:.55}to{transform:translate(-50%,-50%) scale(1);opacity:0}}";
    layer.appendChild(style);
    root.appendChild(layer);
  }

  window.__demoreelCursor = {
    moveTo: function (nx, ny, ms, accent) {
      ensure();
      cursor.style.display = "block";
      cursor.style.transition = "transform " + Math.round(ms) + "ms cubic-bezier(.2,.7,.25,1)";
      // the arrow's tip is at (5,3) in the SVG
      cursor.style.transform = "translate(" + (nx - 5) + "px," + (ny - 3) + "px)";
      x = nx - 5; y = ny - 3;
      return true;
    },
    place: function (nx, ny) {
      ensure();
      cursor.style.display = "block";
      cursor.style.transition = "none";
      cursor.style.transform = "translate(" + (nx - 5) + "px," + (ny - 3) + "px)";
      x = nx - 5; y = ny - 3;
    },
    ripple: function (nx, ny, color) {
      ensure();
      const r = document.createElement("div");
      r.style.cssText = "position:absolute;left:" + nx + "px;top:" + ny + "px;width:44px;height:44px;border-radius:50%;" +
        "border:3px solid " + color + ";animation:__drRipple 450ms ease-out forwards";
      layer.appendChild(r);
      setTimeout(function () { r.remove(); }, 600);
    },
    highlight: function (rx, ry, rw, rh, color, ms) {
      ensure();
      const h = document.createElement("div");
      h.style.cssText = "position:absolute;left:" + (rx - 6) + "px;top:" + (ry - 6) + "px;width:" + (rw + 12) + "px;height:" +
        (rh + 12) + "px;border-radius:10px;border:3px solid " + color + ";box-shadow:0 0 0 6px " + color + "33,0 0 18px " + color +
        "66;opacity:0;transition:opacity 200ms";
      layer.appendChild(h);
      requestAnimationFrame(function () { h.style.opacity = "1"; });
      setTimeout(function () { h.style.opacity = "0"; }, Math.max(ms - 200, 0));
      setTimeout(function () { h.remove(); }, ms + 50);
    }
  };
})();
