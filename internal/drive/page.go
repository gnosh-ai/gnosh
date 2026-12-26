package drive

// pageJS reads a page for browser.read: its title, its address, and its
// text in the order it reads, a line for a heading or a run of text, with
// each element that can be clicked or typed into numbered:
//
//	# Sign in
//	[3] input type=email "Email" value="jae@…"
//	[4] button "Next"
//
// The elements are kept in the page (window.__gnoshRefs) by their numbers,
// for click, type and scroll, until the page is read again. What is not
// shown (display none, hidden, no size) is passed over, and so are scripts
// and styles; open shadow roots and frames of the page's own origin are
// read with it. A password's value is never given. It stops at
// 60,000 characters, and says so.
const pageJS = `(() => {
  const most = 60000, mostNodes = 20000;
  const refs = [null];
  window.__gnoshRefs = refs;
  const out = [];
  let size = 0, cut = false, nodes = 0;
  const push = (s) => {
    if (cut) return;
    if (size + s.length > most) { cut = true; return; }
    out.push(s); size += s.length + 1;
  };
  const squeeze = (s) => String(s || "").replace(/\s+/g, " ").trim();
  const skip = new Set(["SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE", "HEAD", "META", "LINK", "SVG"]);
  const shown = (el) => {
    const st = getComputedStyle(el);
    if (st.display === "none" || st.visibility === "hidden" || st.visibility === "collapse") return false;
    if (st.position === "fixed" || st.position === "sticky" || el.offsetParent !== null || el.tagName === "BODY") return true;
    const r = el.getBoundingClientRect();
    return r.width > 0 || r.height > 0;
  };
  const roles = /^(button|link|checkbox|radio|tab|menuitem|menuitemcheckbox|menuitemradio|option|switch|textbox|combobox|searchbox|slider|spinbutton|treeitem)$/;
  const usable = (el) => {
    const t = el.tagName;
    if (t === "A") return el.hasAttribute("href");
    if (t === "BUTTON" || t === "SELECT" || t === "TEXTAREA" || t === "SUMMARY") return true;
    if (t === "INPUT") return el.type !== "hidden";
    const role = el.getAttribute("role");
    if (role && roles.test(role)) return true;
    if (el.isContentEditable && !(el.parentElement && el.parentElement.isContentEditable)) return true;
    return el.hasAttribute("onclick") || el.hasAttribute("tabindex") && el.tabIndex >= 0 && t !== "DIV" && t !== "SPAN" && t !== "BODY";
  };
  const name = (el) => {
    let s = el.getAttribute("aria-label") || "";
    if (!s && el.getAttribute("aria-labelledby")) {
      s = el.getAttribute("aria-labelledby").split(/\s+/).map((id) => { const l = document.getElementById(id); return l ? l.innerText : ""; }).join(" ");
    }
    if (!s && el.labels && el.labels.length) s = el.labels[0].innerText;
    if (!s && el.tagName !== "INPUT" && el.tagName !== "SELECT" && el.tagName !== "TEXTAREA") s = el.innerText;
    if (!s) s = el.getAttribute("placeholder") || el.getAttribute("title") || el.getAttribute("alt") || el.getAttribute("name") || "";
    if (!s) { const img = el.querySelector("img[alt]"); if (img) s = img.getAttribute("alt"); }
    if (!s && el.tagName === "INPUT" && (el.type === "submit" || el.type === "button")) s = el.value;
    s = squeeze(s);
    return s.length > 120 ? s.slice(0, 120) + "…" : s;
  };
  const line = (el) => {
    const t = el.tagName.toLowerCase();
    let kind = el.getAttribute("role") || t;
    if (t === "input") kind = "input type=" + (el.type || "text");
    refs.push(el);
    let s = "[" + (refs.length - 1) + "] " + kind;
    const n = name(el);
    if (n) s += " " + JSON.stringify(n);
    if (t === "a") s += " -> " + String(el.getAttribute("href")).slice(0, 200);
    if ((t === "input" || t === "textarea" || t === "select") && el.type !== "password" && el.type !== "checkbox" && el.type !== "radio" && el.value) {
      const v = String(el.value);
      s += " value=" + JSON.stringify(v.length > 200 ? v.slice(0, 200) + "…" : v);
    }
    if (el.type === "password" && el.value) s += " (filled)";
    if (el.type === "checkbox" || el.type === "radio") s += el.checked ? " checked" : " unchecked";
    if (el.disabled) s += " disabled";
    if (el.getAttribute("aria-expanded")) s += el.getAttribute("aria-expanded") === "true" ? " expanded" : " collapsed";
    return s;
  };
  const walk = (node) => {
    for (let child = node.firstChild; child && !cut; child = child.nextSibling) {
      if (++nodes > mostNodes) { cut = true; return; }
      if (child.nodeType === 3) {
        const s = squeeze(child.textContent);
        if (s) push(s);
        continue;
      }
      if (child.nodeType !== 1) continue;
      const el = child;
      if (skip.has(el.tagName.toUpperCase()) || !shown(el)) continue;
      if (usable(el)) { push(line(el)); continue; }
      if (/^H[1-6]$/.test(el.tagName) && !el.querySelector("a[href], button, input, select, textarea, [role], [contenteditable]")) {
        const s = squeeze(el.innerText);
        if (s) push("#".repeat(Number(el.tagName[1])) + " " + s);
        continue;
      }
      if (el.tagName === "IMG") {
        const a = squeeze(el.getAttribute("alt"));
        if (a) push("(picture: " + a + ")");
        continue;
      }
      if (el.tagName === "IFRAME") {
        let doc = null;
        try { doc = el.contentDocument; } catch (e) {}
        if (doc && doc.body) walk(doc.body);
        else push("(frame: " + String(el.getAttribute("src") || "").slice(0, 200) + ")");
        continue;
      }
      if (el.shadowRoot) walk(el.shadowRoot);
      walk(el);
    }
  };
  if (document.body) walk(document.body);
  return {url: location.href, title: document.title, text: out.join("\n"), cut};
})()`
