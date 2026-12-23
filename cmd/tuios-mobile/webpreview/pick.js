(fx, fy) => {
  const cut = (s, n) => String(s ?? "").replace(/\s+/g, " ").trim().slice(0, n);
  const vv = window.visualViewport;
  const view = vv ? { x: vv.offsetLeft, y: vv.offsetTop, w: vv.width, h: vv.height } : { x: 0, y: 0, w: innerWidth, h: innerHeight };
  const x = view.x + fx * view.w, y = view.y + fy * view.h;
  let el = document.elementFromPoint(x, y);
  while (el && el.shadowRoot) {
    const inner = el.shadowRoot.elementFromPoint(x, y);
    if (!inner || inner === el) break;
    el = inner;
  }
  if (!el) return null;
  const up = (e) => e.parentElement || (e.getRootNode() || {}).host || null;
  const acts = "a[href],button,input,select,textarea,summary,[role=button],[role=link],[role=tab],[role=menuitem],[role=checkbox],[role=radio],[role=switch],[role=option]";
  for (let e = el, i = 0; e && i < 8; e = up(e), i++) {
    if (e.matches(acts)) { el = e; break; }
  }
  if (el.ownerSVGElement) el = el.ownerSVGElement;

  const tag = el.localName, type = (el.getAttribute("type") || "").toLowerCase();
  const field = tag === "input" || tag === "textarea" || tag === "select";
  const inputs = { button: "button", submit: "button", reset: "button", image: "button", checkbox: "checkbox", radio: "radio", range: "slider", search: "searchbox" };
  const tags = { a: "link", textarea: "textbox", select: "combobox", img: "image", svg: "image", p: "paragraph", li: "listitem", ul: "list", ol: "list", nav: "navigation", td: "cell", th: "columnheader", tr: "row" };
  const role = (el.getAttribute("role") || "").trim().split(/\s+/)[0] ||
    (tag === "input" ? inputs[type] || "textbox" : /^h[1-6]$/.test(tag) ? "heading" : tags[tag] || tag);
  const named = () => {
    const ids = (el.getAttribute("aria-labelledby") || "").split(/\s+/).filter(Boolean);
    const by = ids.map((id) => el.getRootNode().getElementById(id)).filter(Boolean).map((e) => e.innerText).join(" ");
    return el.getAttribute("aria-label") || by || el.getAttribute("alt");
  };
  const words = named() ||
    (field ? (inputs[type] === "button" && el.value) || (el.labels && el.labels[0] && el.labels[0].innerText) || el.placeholder : el.innerText) ||
    el.getAttribute("title") || "";

  const only = (root, sel, e) => {
    const all = root.querySelectorAll(sel);
    return all.length === 1 && all[0] === e;
  };
  const selector = (e) => {
    const root = e.getRootNode();
    let path = "";
    for (let at = e; at && at.nodeType === 1; at = at.parentElement) {
      const test = at.getAttribute("data-testid");
      const own = at.id ? "#" + CSS.escape(at.id) : test ? '[data-testid="' + CSS.escape(test) + '"]' : "";
      if (own && only(root, own, at)) { path = own + path; break; }
      const same = at.parentElement ? [...at.parentElement.children].filter((s) => s.localName === at.localName) : [];
      path = CSS.escape(at.localName) + (same.length > 1 ? ":nth-of-type(" + (same.indexOf(at) + 1) + ")" : "") + path;
      if (only(root, path, e)) break;
      if (at.parentElement) path = " > " + path;
    }
    return (root.host ? selector(root.host) + " >> " : "") + path;
  };
  const r = el.getBoundingClientRect();
  return {
    role: cut(role.toLowerCase(), 24),
    words: cut(words, 400),
    selector: cut(selector(el), 800),
    path: cut(location.pathname + location.search + location.hash, 600),
    width: Math.round(innerWidth),
    height: Math.round(innerHeight),
    box: [(r.left - view.x) / view.w, (r.top - view.y) / view.h, (r.right - view.x) / view.w, (r.bottom - view.y) / view.h],
  };
}
