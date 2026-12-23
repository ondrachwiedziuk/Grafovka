import { $, PHASES, api, clockTime, el, listen, needsHttps, setBadge, showScores, showSieges, showTimer, swatch, toast } from "./common.js";
import { AreaEditor } from "./area.js";
import { GraphMap } from "./graph.js";
import { Printer, drawLabel } from "./label.js";
import { Log } from "./log.js";
import { navInbox, showMessages } from "./messages.js";

let game; // with codes of nodes
let state;
let graph;

// change sends a change of the settings and shows the result. It returns whether it was done.
async function change(method, path, body, message = "Uloženo") {
  try {
    showGame(await api(method, `/api/admin/${path}`, body));
    toast(message, "ok");
    return true;
  } catch (error) {
    if (error.status === 401) showLogin();
    toast(error.message);
    return false;
  }
}

// Login

function showLogin(needed = true) {
  $("#login").hidden = !needed;
  $("#header").hidden = $("#admin").hidden = $("#nav").hidden = needed;
}

$("#login-form").onsubmit = async (event) => {
  event.preventDefault();
  try {
    showGame(await api("POST", "/api/admin/login", { password: $("#password").value }));
    $("#password").value = "";
    enter();
  } catch (error) {
    toast(error.message);
  }
};

let entered = false;
function enter() {
  showLogin(false);
  showTab(location.hash.slice(1) || "game");
  if (entered) return;
  entered = true;
  let seen = "";
  let loading = false;
  listen(async (s) => {
    state = s;
    inbox.update(s);
    const now = `${s.version} ${s.phase} ${s.log}`;
    if (now !== seen && !loading) {
      loading = true;
      try { // someone else changed the settings, or something in the game changed
        showGame(await api("GET", "/api/admin/game"));
      } catch (error) {
        if (error.status === 401) showLogin();
        return;
      } finally {
        loading = false;
      }
      seen = now;
      if (tab === "log") showLog();
    }
    showState();
  });
}

// The preparation of the game has more sections under one entry of the navigation.
const SECTIONS = ["setup", "teams", "nodes", "labels"];

let tab; // the name of the panel
function showTab(name) {
  const panels = [...document.querySelectorAll("[data-panel]")];
  if (!panels.some((p) => p.dataset.panel === name)) name = "game";
  for (const p of panels) p.hidden = p.dataset.panel !== name;
  const inSetup = SECTIONS.includes(name);
  for (const t of document.querySelectorAll("[data-tab]")) {
    if (t.dataset.tab === (inSetup ? "setup" : name)) t.setAttribute("aria-current", "page");
    else t.removeAttribute("aria-current");
  }
  $("#sections").hidden = !inSetup;
  for (const b of document.querySelectorAll("[data-section]")) b.setAttribute("aria-pressed", b.dataset.section === name);
  if (inSetup) localStorage.setItem("admin-section", name);
  tab = name;
  history.replaceState(null, "", `#${name}`);
  scrollTo(0, 0);
  if (name === "chat") showChat();
  if (name === "log") showLog();
  if (name === "setup") showArchives();
  if (name === "nodes") {
    if (!graph) {
      graph = new GraphMap($("#map"), { onNode: clickNode, onClick: clickMap });
      area = new AreaEditor(graph, hint);
      graph.setGame(game);
      if (state) graph.setState(state.nodes);
    }
    graph.map.invalidateSize();
    if (!graph.fitted) graph.fit();
    hint();
  }
}
for (const t of document.querySelectorAll("[data-tab]")) {
  t.onclick = (event) => {
    event.preventDefault();
    // The preparation opens where it was left.
    showTab(t.dataset.tab === "setup" ? localStorage.getItem("admin-section") || "setup" : t.dataset.tab);
  };
}
for (const b of document.querySelectorAll("[data-section]")) b.onclick = () => showTab(b.dataset.section);

function showState() {
  showTimer(state);
  $("#phase").textContent = PHASES[state.phase];
  showScores($("#scores"), game, state.points);
  showSieges($("#sieges"), game, state.nodes);
  graph?.setState(state.nodes);
  $("#pause").textContent = state.phase === "paused" ? "▶ Pokračovat ve hře" : "⏸ Pozastavit hru";
  $("#pause").disabled = !["running", "paused"].includes(state.phase);
  $("#backup-error").hidden = !state.backup.error;
  $("#backup").textContent = state.backup.at ? `Poslední automatická záloha: ${clockTime(state.backup.at)}` : "";
  setBadge($("#problem-count"), ["unset", "waiting"].includes(state.phase) ? game.problems.length : 0);
  showLock();
}

// showLock turns off what changes the map when the server would refuse it.
function showLock() {
  const { locked } = state;
  for (const p of document.querySelectorAll(".lock")) {
    p.hidden = !locked;
    p.textContent = (["running", "paused"].includes(state.phase) ? "🔒 Hra běží" : "🔒 Existuje záznam hry (archivuj nebo smaž ho v části Příprava → Obecné)")
      + ", takže stanoviště, hrany, základny a herní oblast teď nelze měnit.";
  }
  $("#team-base").disabled = $("#team-delete").disabled = locked;
  $("#node-new").disabled = $("#edge-mode").disabled = $("#area-mode").disabled = locked || areaMode;
  if (graph && locked && (edgeMode || areaMode || editedNode !== null)) { // the game has just started
    editNode(undefined);
    setEdgeMode(false);
    setAreaMode(false);
  }
  if (graph) hint();
}

// showGame shows new settings everywhere, except for forms which someone may be filling in.
function showGame(fresh) {
  const changed = fresh.version !== game?.version;
  const scheduleChanged = !game || game.start !== fresh.start || game.duration_minutes !== fresh.duration_minutes;
  game = fresh;
  if (scheduleChanged) showSchedule();
  showLogSize();
  $("#problems").replaceChildren(...game.problems.map((p) => el("li", {}, `⚠ ${p}`)));
  if (!game.problems.length) $("#problems").append(el("li", {}, "✓ Všechno vypadá v pořádku."));
  if (!changed) return;
  showTeams();
  showLabels();
  $("#scores-status").textContent = game.hide_scores
    ? "Hráči nevidí skóre, statistiky ani záznam hry. Mapu vidí."
    : "Hráči vidí skóre, statistiky i záznam hry.";
  $("#scores-toggle").textContent = game.hide_scores ? "Zobrazit skóre hráčům" : "Skrýt skóre před hráči";
  graph?.setGame(game);
  if (areaMode) area.show(); // what is not saved yet
  if (graph && !edgeMode && editedNode) graph.select(editedNode);
}

// Game

function showSchedule() {
  $("#duration").value = game.duration_minutes;
  if (!game.start) {
    $("#start").value = "";
    return;
  }
  const start = new Date(game.start);
  $("#start").value = new Date(start - start.getTimezoneOffset() * 60000).toISOString().slice(0, 16);
}

$("#schedule").onsubmit = (event) => {
  event.preventDefault();
  const start = $("#start").value;
  change("PUT", "schedule", {
    start: start ? new Date(start).toISOString() : null, // the input is in the time zone of this device
    duration_minutes: Number($("#duration").value),
  });
};

$("#pause").onclick = () => {
  const paused = state.phase !== "paused";
  change("PUT", "pause", { paused }, paused ? "Hra je pozastavená" : "Hra pokračuje");
};

$("#scores-toggle").onclick = () => {
  const hidden = !game.hide_scores;
  change("PUT", "scores", { hidden }, hidden ? "Skóre je skryté" : "Hráči vidí skóre");
};

function showLogSize() {
  $("#log-size").textContent = `Počet záznamů: ${game.events}`;
}

$("#reset").onclick = async () => {
  const name = prompt("Hra se uloží do archivu i se zprávami, a pak začne od nuly. Jak se má v archivu jmenovat?",
    `Hra ${new Date(game.start || Date.now()).toLocaleDateString("cs")}`);
  if (name === null) return;
  if (await change("POST", "archive", { name }, "Hra je v archivu a začíná od nuly")) showArchives();
};

$("#delete-game").onclick = () => {
  const running = ["running", "paused"].includes(state.phase) ? "POZOR, hra právě běží! " : "";
  if (confirm(`${running}Smazat všechny skeny a zprávy bez uložení do archivu? Týmy, mapa a čas hry zůstanou.`)) {
    change("DELETE", "log", undefined, "Hra je smazaná a začíná od nuly");
  }
};

async function showArchives() {
  let list;
  try {
    list = await api("GET", "/api/archive");
  } catch (error) {
    return toast(error.message);
  }
  $("#archives").replaceChildren(...list.map((a) => el("div", { className: "item" },
    el("a", { href: `/stats?archive=${a.id}` }, a.name),
    el("span", { className: "muted" }, new Date(a.created).toLocaleDateString("cs")),
    el("button", { type: "button", className: "small", onclick: async () => {
      if (confirm(`Smazat z archivu ${a.name}? Nejde to vrátit.`) && await change("DELETE", `archive/${a.id}`, undefined, "Smazáno")) showArchives();
    } }, "Smazat"))));
}

// Log

const log = new Log((id) => change("DELETE", `log/${id}`, undefined, "Sken je smazaný a hra přepočítaná"));

function showLog() {
  log.load(game).catch((error) => toast(error.message));
}

// Messages

let room = 0;
const inbox = navInbox({ admin: true, onChange: () => { if (tab === "chat") showChat(); } });

function showChat() {
  if (!document.hidden) inbox.markRead(room);
  if (!game.teams.some((t) => t.id === room)) room = 0;
  $("#rooms").replaceChildren(...[{ id: 0, name: "Všichni" }, ...game.teams].map((t) => {
    const badge = el("span", { className: "badge" });
    setBadge(badge, inbox.unread(t.id));
    return el("button", { type: "button", "aria-pressed": t.id === room, onclick: () => { room = t.id; showChat(); } },
      t.color ? swatch(t.color) : "", t.name, badge);
  }));
  $("#room-note").textContent = room === 0 ? "Vidí všichni. Tvoje zprávy se hráčům ukážou přes mapu." : "Vidí jen tento tým a organizátoři.";
  setBadge($("#nav [data-badge]"), inbox.unread());
  showMessages($("#messages"), inbox, room, game.teams, async (m) => {
    if (!confirm(`Smazat zprávu „${m.text}“?`)) return;
    api("DELETE", `/api/admin/messages/${m.id}`).catch((error) => toast(error.message));
  });
}

$("#message-form").onsubmit = async (event) => {
  event.preventDefault();
  const text = $("#text").value;
  $("#text").value = "";
  try {
    await api("POST", "/api/admin/messages", { room, text });
  } catch (error) {
    $("#text").value = text; // so that it is not lost
    toast(error.message);
  }
};

// Teams

let editedTeam = 0; // 0 is a new one

function showTeams() {
  const names = new Map(game.nodes.map((n) => [n.id, n.name]));
  $("#team-list").replaceChildren(...game.teams.map((t) => el("button", { type: "button", className: "item", onclick: () => editTeam(t) },
    swatch(t.color), el("b", {}, t.name), el("span", { className: "muted" }, `${t.base_id ? names.get(t.base_id) : "bez základny"}${t.password ? "" : ", bez hesla"}`))),
  el("button", { type: "button", className: "item", onclick: () => editTeam(null) }, "＋ Nový tým"));
  const selected = $("#team-base").value;
  $("#team-base").replaceChildren(new Option("– žádná –", 0), ...game.nodes.map((n) => {
    const owner = game.teams.find((t) => t.base_id === n.id);
    return new Option(owner ? `${n.name} (${owner.name})` : n.name, n.id);
  }));
  $("#team-base").value = selected;
  if (!$("#team-title").textContent || !game.teams.some((t) => t.id === editedTeam)) editTeam(null);
}

function editTeam(team) {
  editedTeam = team?.id || 0;
  $("#team-title").textContent = team ? `Tým ${team.name}` : "Nový tým";
  $("#team-name").value = team?.name || "";
  $("#team-color").value = (team?.color || "#3366cc").toLowerCase();
  $("#team-base").value = team?.base_id || 0;
  $("#team-password").value = team ? team.password || "" : newPassword();
  $("#team-delete").hidden = $("#team-cancel").hidden = !team;
}

// newPassword is easy to dictate and to type on a phone: no letters which look like others.
function newPassword() {
  const letters = "abcdefghjkmnpqrstuvwxyz";
  return [...crypto.getRandomValues(new Uint32Array(6))].map((n) => letters[n % letters.length]).join("");
}
$("#team-generate").onclick = () => { $("#team-password").value = newPassword(); };

$("#team-form").onsubmit = async (event) => {
  event.preventDefault();
  const body = { name: $("#team-name").value, color: $("#team-color").value, base_id: Number($("#team-base").value), password: $("#team-password").value };
  if (await change(editedTeam ? "PUT" : "POST", editedTeam ? `teams/${editedTeam}` : "teams", body)) editTeam(null);
};
$("#team-cancel").onclick = () => editTeam(null);
$("#team-delete").onclick = () => {
  if (confirm(`Smazat tým ${$("#team-name").value}?`)) change("DELETE", `teams/${editedTeam}`, undefined, "Smazáno");
};

// Nodes and edges

let editedNode = null; // null when the form is closed, 0 for a new node
let edgeMode = false;
let edgeStart = 0;
let areaMode = false;
let area; // AreaEditor
let placeMarker;

const nodeName = (id) => game.nodes.find((n) => n.id === id)?.name;

function hint() {
  let text = "Klepni na stanoviště, které chceš upravit.";
  if (state?.locked) {
    text = "";
  } else if (areaMode) {
    text = area.corners.length < 3 ? "Klepáním do mapy přidávej rohy oblasti, postupně po obvodu. Potřebuješ aspoň tři."
      : "Rohy můžeš posouvat, klepnutím se odeberou. Další přidáš klepnutím do mapy, nebo tažením za střed strany.";
  } else if (edgeMode) {
    text = edgeStart ? `${nodeName(edgeStart)}: klepni na druhé stanoviště, hrana se přidá nebo odebere.` : "Klepni na první stanoviště hrany.";
  } else if (editedNode !== null) {
    text = "Klepnutím do mapy vybereš polohu.";
  }
  if ($("#map-hint").textContent !== text) $("#map-hint").textContent = text; // it is read aloud
}

function editNode(node) { // undefined closes the form, null is a new node
  editedNode = node === undefined ? null : node?.id || 0;
  $("#node-form").hidden = editedNode === null;
  placeMarker?.remove();
  placeMarker = null;
  if (editedNode !== null) {
    setEdgeMode(false);
    $("#node-title").textContent = node ? `Stanoviště ${String(node.id).padStart(3, "0")}` : "Nové stanoviště";
    $("#node-name").value = node?.name || "";
    $("#node-lat").value = node?.lat ?? "";
    $("#node-lon").value = node?.lon ?? "";
    $("#node-delete").hidden = !node;
  }
  graph.select(editedNode || 0);
  hint();
}

function setEdgeMode(on) {
  edgeMode = on;
  edgeStart = 0;
  $("#edge-mode").setAttribute("aria-pressed", on);
  graph.select(0);
  hint();
}

function setAreaMode(on) {
  if (areaMode === on) return;
  areaMode = on;
  $("#area-mode").setAttribute("aria-pressed", on);
  $("#area-form").hidden = !on;
  $("#area-delete").hidden = !game.play_area;
  if (on) area.open(game.play_area || []);
  else area.close();
  showLock();
}

async function clickNode(id) {
  if (state?.locked || areaMode) return;
  if (!edgeMode) return editNode(game.nodes.find((n) => n.id === id));
  if (!edgeStart || edgeStart === id) {
    edgeStart = edgeStart ? 0 : id;
    graph.select(edgeStart);
    return hint();
  }
  const a = edgeStart;
  edgeStart = 0;
  const removed = game.nodes.find((n) => n.id === a).neighbors.includes(id);
  await change("POST", "edges", { a, b: id }, `Hrana ${nodeName(a)} – ${nodeName(id)} ${removed ? "odebrána" : "přidána"}`);
  graph.select(edgeStart);
  hint();
}

function clickMap(place) {
  if (areaMode) area.add(place);
  else setPlace(place);
}

function setPlace({ lat, lng }) {
  if (editedNode === null) return;
  $("#node-lat").value = lat.toFixed(6);
  $("#node-lon").value = lng.toFixed(6);
  placeMarker ??= L.circleMarker([lat, lng], { radius: 9, color: "#e600e6", weight: 4, fillOpacity: 0.3, interactive: false }).addTo(graph.map);
  placeMarker.setLatLng([lat, lng]);
}

$("#node-new").onclick = () => {
  editNode(null);
  $("#node-form").scrollIntoView({ behavior: "smooth", block: "nearest" });
};
$("#edge-mode").onclick = () => {
  const on = !edgeMode;
  editNode(undefined);
  setEdgeMode(on);
};
$("#area-mode").onclick = () => {
  editNode(undefined);
  setEdgeMode(false);
  setAreaMode(true);
};
$("#area-cancel").onclick = () => setAreaMode(false);
$("#area-form").onsubmit = async (event) => {
  event.preventDefault();
  if (area.corners.length < 3) return toast("Oblast potřebuje aspoň tři rohy.");
  if (await change("PUT", "area", { corners: area.corners })) setAreaMode(false);
};
$("#area-delete").onclick = async () => {
  if (confirm("Smazat herní oblast?") && await change("PUT", "area", { corners: [] }, "Smazáno")) setAreaMode(false);
};
$("#node-cancel").onclick = () => editNode(undefined);
$("#node-delete").onclick = async () => {
  if (confirm(`Smazat stanoviště ${nodeName(editedNode)}?`) && await change("DELETE", `nodes/${editedNode}`, undefined, "Smazáno")) editNode(undefined);
};
$("#node-gps").onclick = () => {
  if (needsHttps("Polohu")) return toast(needsHttps("Polohu"));
  if (!navigator.geolocation) return toast("Prohlížeč neumí zjistit polohu.");
  toast("Zjišťuji polohu…", "ok");
  navigator.geolocation.getCurrentPosition(({ coords }) => {
    const place = { lat: coords.latitude, lng: coords.longitude };
    setPlace(place);
    graph.map.setView(place, 19);
    toast(`Poloha s přesností ${Math.round(coords.accuracy)} m`, "ok");
  }, (error) => {
    toast(error.code === error.PERMISSION_DENIED ? "Povol prohlížeči přístup k poloze." : "Polohu se nepodařilo zjistit.");
  }, { enableHighAccuracy: true, timeout: 20000 });
};
$("#node-form").onsubmit = async (event) => {
  event.preventDefault();
  const [lat, lon] = ["#node-lat", "#node-lon"].map((id) => Number($(id).value.trim().replace(",", ".") || NaN));
  if (!Number.isFinite(lat) || !Number.isFinite(lon)) return toast("Souřadnice zadej jako desetinná čísla, třeba 50.0875.");
  const body = { name: $("#node-name").value, lat, lon };
  if (await change(editedNode ? "PUT" : "POST", editedNode ? `nodes/${editedNode}` : "nodes", body)) editNode(undefined);
};

// Labels

const printer = new Printer();
let printing = false;

function showPrinter() {
  $("#printer-connect").disabled = $("#print-all").disabled = $("#label-print").disabled = !Printer.supported || printing;
  $("#printer-status").textContent = needsHttps("Tisk")
    ? `${needsHttps("Tisk")} Štítek si můžeš stáhnout jako PNG.`
    : !Printer.supported ? "Tento prohlížeč neumí tisknout přímo na Bluetooth tiskárnu. Zkus Chrome na počítači, nebo si štítek stáhni jako PNG."
      : printing ? "Tisknu…"
        : printer.port ? "Tiskárna je vybraná." : "Spáruj tiskárnu s počítačem přes Bluetooth a pak ji tu vyber.";
}

function showLabels() {
  $("#code-type").textContent = game.code_type === "aztec"
    ? "Štítky mají Aztec kódy. Aplikace je přečte, ale některé fotoaplikace v telefonech ne."
    : "Štítky mají QR kódy.";
  $("#label-list").replaceChildren(...game.nodes.map((n) => el("button", { type: "button", className: "item", onclick: () => openLabel(n) },
    el("code", {}, game.codes[n.id].code), el("b", {}, n.name))));
}

const draw = (canvas, node) => drawLabel(canvas, node.name, game.codes[node.id].code, game.codes[node.id].url, game.code_type);

async function openLabel(node) {
  const canvas = $("#label-canvas");
  await draw(canvas, node);
  $("#label-download").href = canvas.toDataURL("image/png");
  $("#label-download").download = `stitek-${game.codes[node.id].code}.png`;
  $("#label-dialog").showModal();
}

async function print(getCanvases) {
  if (printing) return;
  printing = true;
  showPrinter();
  try {
    if (!printer.port) await printer.choose(); // first, as it needs a fresh click
    await printer.print(await getCanvases());
    toast("Odesláno do tiskárny", "ok");
  } catch (error) {
    if (error.name !== "NotFoundError") toast(`Tisk se nepovedl, je tiskárna zapnutá a spárovaná? (${error.message})`);
  } finally {
    printing = false;
    showPrinter();
  }
}

$("#printer-connect").onclick = () => printer.choose().then(showPrinter, () => {}); // rejected when nothing is chosen
$("#print-all").onclick = () => {
  if (!confirm(`Vytisknout štítky všech stanovišť (${game.nodes.length})?`)) return;
  print(() => Promise.all(game.nodes.map(async (node) => {
    const canvas = document.createElement("canvas");
    await draw(canvas, node);
    return canvas;
  })));
};
$("#label-print").onclick = () => {
  $("#label-dialog").close(); // messages would be hidden behind it
  print(async () => [$("#label-canvas")]);
};
$("#label-close").onclick = () => $("#label-dialog").close();

printer.restore().catch(() => {}).then(showPrinter);
try {
  showGame(await api("GET", "/api/admin/game"));
  enter();
} catch (error) {
  showLogin();
  if (error.status !== 401) toast(error.message);
}
