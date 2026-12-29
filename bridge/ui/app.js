"use strict";
// כל התוכן שמגיע מהודעות מוצג דרך textContent בלבד (בלי הזרקת HTML), כדי שהודעה זדונית לא תריץ קוד.
const $ = (s) => document.querySelector(s);
function el(tag, attrs, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (k === "class") e.className = v;
    else if (k.startsWith("on")) e.addEventListener(k.slice(2), v);
    else if (v === true) e.setAttribute(k, "");
    else if (v !== false && v != null) e.setAttribute(k, v);
  }
  for (const c of kids.flat()) if (c != null && c !== false) e.append(c.nodeType ? c : document.createTextNode(String(c)));
  return e;
}
async function api(path, opts) {
  const r = await fetch(path, Object.assign({ credentials: "same-origin" }, opts));
  if (r.status === 401) { location.href = "/login"; throw new Error("auth"); }
  if (!r.ok) throw new Error((await r.text()) || r.statusText);
  return r.json();
}
const post = (p, body) => api(p, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body || {}) });
const fmt = (ts) => ts ? new Date(ts * 1000).toLocaleString("he-IL", { dateStyle: "short", timeStyle: "short" }) : "";
const phone = (jid) => (jid || "").split("@")[0];
const KINDS = ["מטופל", "חבר", "משפחה", "עבודה", "לא מוכר"], TONES = ["רשמי", "חברי", "חם"];
const AUTO = { draft_only: "טיוטה בלבד, באישורי", auto_scheduling: "מענה אוטומטי לתיאום פגישות", auto_full: "מענה אוטומטי מלא" };
const ACTION = { send: "שליחה", draft: "יצירת טיוטה", read_messages: "קריאת הודעות", search: "חיפוש", kill: "עצור הכול", resume: "חידוש", approve_draft: "אישור טיוטה", confirm_draft_mcp: "אישור בשיחה", set_contact: "עדכון איש קשר", needs_reply: "מה דורש תשובה", context: "הקשר הודעה", injection_suspected: "חשד להזרקה" };

let status = {}, view = "overview", timer = null;

function pill(text, cls) { return el("span", { class: "pill " + (cls || "") }, text); }
function renderHeader() {
  const h = $("#hdr"); h.replaceChildren(
    el("h1", {}, "קלוד העוזר האישי — לוח בקרה"),
    pill(status.version || "", ""),
    status.needs_pairing ? pill("נדרש צימוד מחדש", "bad") : status.connected ? pill("מחובר לוואטסאפ", "ok") : pill("לא מחובר", "bad"),
    status.killed ? pill("מושהה", "bad") : status.read_only ? pill("קריאה בלבד", "warn") : pill("שליחה פעילה", "ok"),
    status.killed
      ? el("button", { class: "b okb", onclick: async () => { if (confirm("לחדש את הפעילות?")) { await post("/api/resume"); await refresh(); } } }, "חדש פעילות")
      : el("button", { class: "b dng", onclick: async () => { if (confirm("לעצור הכול? שליחה תיעצר וכל הטיוטות יבוטלו.")) { await post("/api/kill"); await refresh(); } } }, "עצור הכול"));
}
function stat(title, big, sub) { return el("div", { class: "card" }, el("h3", {}, title), el("div", { class: "big" }, big), sub ? el("div", { class: "muted" }, sub) : null); }

async function vOverview(m) {
  const s = status;
  m.append(el("div", { class: "grid" },
    stat("חיבור לוואטסאפ", s.needs_pairing ? "נדרש צימוד מחדש" : s.connected ? "מחובר" : "לא מחובר", s.needs_pairing ? "הפעל את הגשר וסרוק QR" : ""),
    stat("מצב שליחה", s.killed ? "מושהה" : s.read_only ? "קריאה בלבד" : "פעיל", s.read_only ? "שום הודעה לא תישלח" : "שליחה באישורך או לפי רמת העצמאות"),
    stat("מענה אוטומטי", s.auto_reply_enabled ? "זמין" : "כבוי", s.auto_reply_enabled ? (s.active_hours ? "שעות: " + s.active_hours + (s.active_now ? " (עכשיו פעיל)" : " (עכשיו מחוץ לשעות)") : "בכל שעה") : "אין מפתח Claude API"),
    stat("הודעות יוצאות ב-24 שעות", s.sent_24h + " / " + s.daily_cap, "מגבלה לדקה: " + s.per_minute),
    stat("טיוטות ממתינות", String(s.pending_drafts), s.pending_drafts ? "בלשונית טיוטות" : "")));
  m.append(el("div", { class: "card" }, el("h3", {}, "רשימת בדיקות"),
    el("ol", {},
      el("li", {}, "שלח הודעה מהוואטסאפ האישי למספר העוזר, ובדוק שהיא מופיעה בלשונית שיחות."),
      el("li", {}, "סגור את הגשר, שלח הודעה נוספת, הפעל מחדש ובדוק שהיא הגיעה."),
      el("li", {}, "ב-Claude Desktop בקש: \"מה דורש תשובה?\"."),
      el("li", {}, "הגדר סוג קשר ורמת עצמאות לכל איש קשר בלשונית אנשי קשר. כברירת מחדל הכול טיוטה בלבד."))));
}

async function vChats(m) {
  const chats = await api("/api/chats?limit=200");
  const list = el("div", { class: "card", style: null }), pane = el("div", { class: "card" }, el("div", { class: "muted" }, "בחר שיחה"));
  async function open(c, node) {
    list.querySelectorAll(".item").forEach((i) => i.classList.remove("on")); node.classList.add("on");
    const ms = await api("/api/messages?limit=100&chat=" + encodeURIComponent(c.jid));
    pane.replaceChildren(el("div", {}, el("h3", {}, (c.name || phone(c.jid)) + " · " + c.kind),
      ms.length ? ms.map((x) => el("div", { class: "msg" + (x.from_me ? " me" : "") + (x.suspicious_injection ? " sus" : "") },
        x.text, el("small", {}, fmt(x.ts) + (x.by_assistant ? " · נשלח ע\"י העוזר" : "") + (x.suspicious_injection ? " · חשד להזרקת פקודה" : ""))))
        : el("div", { class: "muted" }, "אין הודעות")));
  }
  if (!chats.length) list.append(el("div", { class: "muted" }, "עוד אין שיחות."));
  for (const c of chats) { const n = el("div", { class: "item", onclick: () => open(c, n) }, el("b", {}, c.name || phone(c.jid)), el("span", {}, c.last_text)); list.append(n); }
  m.append(el("div", { class: "split" }, list, pane));
}

async function vNeeds(m) {
  const rows = await api("/api/needs_reply?limit=30");
  if (!rows.length) return m.append(el("div", { class: "card" }, "אין שיחות שממתינות לתשובה."));
  m.append(el("div", { class: "card" }, el("table", {}, el("tr", {}, ["איש קשר", "סוג", "הודעה אחרונה", "ממתין (שעות)"].map((t) => el("th", {}, t))),
    rows.map((r) => el("tr", {}, el("td", {}, r.name || phone(r.jid)), el("td", {}, r.kind), el("td", {}, r.last_text), el("td", {}, String(r.waiting_hours)))))));
}

async function vDrafts(m) {
  const ds = await api("/api/ui/drafts");
  if (!ds.length) return m.append(el("div", { class: "card" }, "אין טיוטות ממתינות."));
  for (const d of ds) {
    const ta = el("textarea", {}, d.text); ta.value = d.text;
    const chk = el("input", { type: "checkbox" });
    const msg = el("span", { class: "err" });
    m.append(el("div", { class: "card" },
      el("div", { class: "muted" }, "אל: " + (d.name || "ללא שם") + " (" + d.kind + ") · " + phone(d.chat_jid) + " · מקור: " + d.source),
      ta,
      d.known ? null : el("div", { class: "row" }, el("label", {}, chk, " הנמען לא מוגדר אצלי כאיש קשר. אני מאשר שליחה אליו.")),
      el("div", { class: "row" },
        el("button", { class: "b okb", onclick: async () => { try { await post("/api/ui/approve", { id: d.id, text: ta.value, confirm_unknown: chk.checked }); await refresh(); } catch (e) { msg.textContent = e.message; } } }, "אשר ושלח"),
        el("button", { class: "b", onclick: async () => { await post("/api/ui/reject", { id: d.id }); await refresh(); } }, "דחה"), msg)));
  }
}

async function vContacts(m) {
  const chats = await api("/api/chats?limit=200");
  if (!chats.length) return m.append(el("div", { class: "card" }, "עוד אין שיחות."));
  for (const ch of chats) {
    const c = await api("/api/contact?jid=" + encodeURIComponent(ch.jid));
    const sel = (opts, val) => { const s = el("select", {}, opts.map((o) => el("option", { value: o[0] }, o[1]))); s.value = val; return s; };
    const name = el("input", { value: c.name || ch.name || "" }), kind = sel(KINDS.map((k) => [k, k]), c.kind), tone = sel(TONES.map((k) => [k, k]), c.tone),
      auto = sel(Object.entries(AUTO), c.autonomy), nd = el("input", { type: "checkbox" }), notes = el("input", { value: c.notes || "", size: 30 }), st = el("span", { class: "muted" });
    nd.checked = !!c.no_disclaimer;
    m.append(el("div", { class: "card" }, el("b", {}, c.name || ch.name || "ללא שם"), " ", el("code", {}, phone(ch.jid)),
      el("div", { class: "row" }, "שם: ", name, " סוג: ", kind, " טון: ", tone),
      el("div", { class: "row" }, "עצמאות: ", auto, el("label", {}, nd, " בלי תזכורת \"נכתב ע\"י העוזר\"")),
      el("div", { class: "row" }, "הערות: ", notes, el("button", { class: "b pri", onclick: async () => {
        try { await post("/api/contact", { JID: ch.jid, Name: name.value, Kind: kind.value, Tone: tone.value, Autonomy: auto.value, Notes: notes.value, NoDisclaimer: nd.checked }); st.textContent = "נשמר"; } catch (e) { st.textContent = e.message; }
      } }, "שמור"), st)));
  }
}

async function vAudit(m) {
  const rows = await api("/api/audit?limit=200");
  m.append(el("div", { class: "card" }, el("div", { class: "muted" }, "נשמר 30 יום, בלי תוכן הודעות ובלי מספרי טלפון."),
    el("table", {}, el("tr", {}, ["זמן", "מי", "פעולה", "שיחה", "תוצאה"].map((t) => el("th", {}, t))),
      rows.map((r) => el("tr", {}, el("td", {}, fmt(r.ts)), el("td", {}, r.actor), el("td", {}, ACTION[r.action] || r.action), el("td", {}, r.chat), el("td", {}, r.result))))));
}

function vHelp(m) {
  const c = (t, ...k) => m.append(el("div", { class: "card" }, el("h3", {}, t), ...k));
  c("חיבור Claude Desktop", el("ol", {}, el("li", {}, "חלץ את חבילת ה-MCP והרץ setup-mcp.bat."), el("li", {}, "הדבק את הנתיב לתיקיית data של הגשר (שם נמצא הקובץ token)."), el("li", {}, "סגור את Claude Desktop לגמרי ופתח מחדש.")));
  c("מה Claude יכול לעשות", el("ul", {}, el("li", {}, "לקרוא, לחפש ולסכם שיחות, ולהציג מה דורש תשובה."), el("li", {}, "לנסח טיוטות. שליחה באישורך בלבד (בלשונית טיוטות, או בחלון האישור שנפתח ב-Claude)."), el("li", {}, "הוא לא יכול להעלות רמת עצמאות, ולא לחדש אחרי \"עצור הכול\".")));
  c("שעות פעילות ושליחה", el("div", {}, "מענה אוטומטי נשלח רק בשעות הפעילות (ACTIVE_HOURS בקובץ .env). להפעלת שליחה: הסר READ_ONLY=1 והוסף ANTHROPIC_API_KEY, והפעל מחדש את הגשר."));
  c("אם משהו לא עובד", el("ul", {}, el("li", {}, "\"נדרש צימוד מחדש\": הפעל את הגשר וסרוק QR."), el("li", {}, "\"לא מחובר\": בדוק אינטרנט, VPN וסינון."), el("li", {}, "הגשר מדפיס בחלון שלו את הגרסה והשגיאות (בלי מספרים).")));
}

const VIEWS = { overview: ["סקירה", vOverview], chats: ["שיחות", vChats], needs: ["דורש תשובה", vNeeds], drafts: ["טיוטות", vDrafts], contacts: ["אנשי קשר", vContacts], audit: ["יומן", vAudit], help: ["עזרה", vHelp] };
function renderNav() {
  $("#nav").replaceChildren(...Object.entries(VIEWS).map(([k, [t]]) =>
    el("button", { class: k === view ? "on" : "", onclick: () => { view = k; refresh(); } }, t + (k === "drafts" && status.pending_drafts ? " (" + status.pending_drafts + ")" : ""))));
}
async function refresh() {
  try { status = await api("/api/status"); } catch (e) { return; }
  renderHeader(); renderNav();
  const m = $("#main"); m.replaceChildren();
  try { await VIEWS[view][1](m); } catch (e) { m.append(el("div", { class: "card err" }, "שגיאה: " + e.message)); }
}
refresh();
clearInterval(timer); timer = setInterval(() => { if (!document.activeElement || !/INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName)) refresh(); }, 20000);
