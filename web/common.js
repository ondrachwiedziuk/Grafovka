// Shared by all pages.

export const $ = (selector) => document.querySelector(selector);

// el builds an element. Strings become text, so names from users are never HTML.
export function el(tag, props = {}, ...children) {
  const e = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (key === "style") e.style.cssText = value;
    else if (key.startsWith("aria-") || key.startsWith("data-")) e.setAttribute(key, value);
    else e[key] = value;
  }
  e.append(...children.filter((c) => c != null));
  return e;
}

// api calls the server and throws an Error with a message for the user.
// timeout is in milliseconds, there is none by default.
export async function api(method, url, body, timeout) {
  let response;
  try {
    response = await fetch(url, {
      method,
      headers: body ? { "Content-Type": "application/json" } : {},
      body: body && JSON.stringify(body),
      signal: timeout ? AbortSignal.timeout(timeout) : undefined,
    });
  } catch {
    throw new Error("Server není dostupný, zkontroluj připojení.");
  }
  const data = await response.json().catch(() => ({ error: "Chyba serveru, zkus to prosím znovu." }));
  if (!response.ok) {
    const error = new Error(data.error || "Chyba serveru, zkus to prosím znovu.");
    error.status = response.status;
    throw error;
  }
  return data;
}

// needsHttps says why the camera, location or printer cannot work: browsers allow them only on
// https:// and localhost. It is empty where they can.
export const needsHttps = (what) => (window.isSecureContext ? "" : `${what} prohlížeč povolí jen na adrese s https://, tahle ji nemá.`);

// myTeam is 0 for observers. They see the map and messages for everybody, but cannot scan or write.
export const myTeam = {
  get: () => Number(localStorage.getItem("team")) || 0,
  set: (id) => localStorage.setItem("team", id),
};

// The nickname is only in this browser, and is sent with messages and scans.
export const myName = {
  get: () => localStorage.getItem("name") || "",
  set: (name) => localStorage.setItem("name", name.trim()),
};

// listen calls onState with every state from the server, about once a second.
// onOnline is told when the connection is lost and when it is back. With the view "player" even
// the admin gets only what players do.
export function listen(onState, onOnline = () => {}, view = "") {
  let source;
  let last = Date.now();
  const connect = () => {
    source?.close();
    last = Date.now();
    // A browser has only 6 connections for one server without HTTP/2, so with more tabs open
    // nothing would load. That is why hidden pages do not keep theirs.
    if (document.hidden) return;
    source = new EventSource(`/api/stream?view=${view}`);
    source.onmessage = (event) => {
      last = Date.now();
      onOnline(true);
      onState(JSON.parse(event.data));
    };
  };
  connect();
  // Phones silently drop connections when they sleep, so watch for silence instead of errors.
  setInterval(() => {
    if (!document.hidden && Date.now() - last > 5000) {
      onOnline(false);
      connect();
    }
  }, 1000);
  document.addEventListener("visibilitychange", connect);
}

// showTeam puts the team, or that this is an observer, to the header.
export function showTeam(team) {
  $("#team-name").textContent = team ? team.name : "Pozorovatel";
  $("#header").style.background = team ? team.color : "";
  $("#header").style.color = team ? inkOn(team.color) : "";
  $("#observer").hidden = !!team;
}

// showTimer writes the time of the game to the header.
export function showTimer(state) {
  $("#timer").textContent = phaseText(state);
  $("#timer").classList.toggle("last-minute", state.phase === "running" && state.seconds <= 60);
}

export const PHASES = {
  unset: "Hra nemá začátek", waiting: "Hra ještě nezačala", running: "Hra běží", paused: "Hra je pozastavená", ended: "Hra skončila",
};

// clockTime is the time of day in the time zone of this device.
export const clockTime = (timestamp) => new Date(timestamp).toLocaleTimeString("cs", { hour: "numeric", minute: "2-digit" });

let toastTimer;
export function toast(message, kind = "error") {
  const box = $("#toast");
  box.textContent = message;
  box.className = `toast ${kind}`;
  box.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { box.hidden = true; }, 5000);
}

export function setBadge(badge, count) {
  badge.hidden = !count;
  badge.textContent = count > 99 ? "99+" : count;
}

export function clock(seconds) {
  const h = Math.floor(seconds / 3600);
  const m = Math.floor((seconds % 3600) / 60);
  const s = String(Math.floor(seconds % 60)).padStart(2, "0");
  return h ? `${h}:${String(m).padStart(2, "0")}:${s}` : `${m}:${s}`;
}

export function phaseText(state) {
  switch (state.phase) {
    case "unset": return "Čas neurčen";
    case "waiting": return state.seconds < 86400 ? `Začátek za ${clock(state.seconds)}` : `Začátek za ${Math.floor(state.seconds / 86400)} d`;
    case "running": return clock(state.seconds);
    case "paused": return `⏸ ${clock(state.seconds)}`;
    default: return "Konec hry";
  }
}

// inkOn picks black or white text for a background.
export function inkOn(color) {
  const [r, g, b] = [1, 3, 5].map((i) => {
    const c = parseInt(color.slice(i, i + 2), 16) / 255;
    return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b > 0.3 ? "#000" : "#fff";
}

export const swatch = (color) => el("span", { className: "swatch", style: `background:${color}` });

export function showScores(list, game, points) {
  if (!points) return list.replaceChildren(el("li", { className: "muted" }, "Průběžné skóre je skryté"));
  const teams = [...game.teams].sort((a, b) => (points[b.id] || 0) - (points[a.id] || 0) || a.id - b.id);
  list.replaceChildren(...teams.map((t) =>
    el("li", { className: t.id === myTeam.get() ? "mine" : "" }, swatch(t.color), t.name + " ", el("b", {}, String(points[t.id] || 0)))));
}

export function showSieges(box, game, nodes) {
  const items = nodes.filter((n) => n.attacker).sort((a, b) => a.left - b.left).map((n) => {
    const node = game.nodes.find((x) => x.id === n.id);
    const attacker = game.teams.find((t) => t.id === n.attacker);
    const owner = game.teams.find((t) => t.id === n.team);
    if (!node || !attacker) return null;
    return el("div", { className: "siege" + (n.team && n.team === myTeam.get() ? " danger" : "") },
      swatch(attacker.color),
      el("span", {}, el("b", {}, node.name), ` – ${attacker.name}${owner ? ` (drží ${owner.name})` : ""}`),
      el("b", { className: "left" }, `${n.left} s`));
  }).filter(Boolean);
  box.replaceChildren(...(items.length ? items : [el("p", { className: "muted" }, "Nikdo nic neobléhá.")]));
}

export function showNav() {
  const links = [["/map", "Mapa"], ["/chat", "Zprávy"], ["/stats", "Statistiky"], ["/rules", "Pravidla"], ["/", "Domů"]];
  const here = location.pathname.startsWith("/c/") ? "/map" : location.pathname;
  $("#nav").replaceChildren(...links.map(([href, text]) => {
    const a = el("a", { href }, text);
    if (href === here) a.setAttribute("aria-current", "page");
    if (href === "/chat") a.append(el("span", { className: "badge", "data-badge": "", hidden: true }));
    return a;
  }));
}
