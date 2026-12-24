import { $, api, el, inkOn, listen, myTeam, needsHttps, showNav, showScores, showSieges, showTeam, showTimer } from "./common.js";
import { GraphMap } from "./graph.js";
import { navInbox } from "./messages.js";
import { ScanQueue } from "./scans.js";
import { needsTurning, tiltedReader } from "./tilted.js";

const team = myTeam.get();
let game;
let graph;
let loading = false;

function chooseTeam() {
  const code = location.pathname.match(/^\/c\/(.+)$/);
  location.replace(code ? `/?c=${code[1]}` : "/");
}

let resultTimer;
function showResult(kind, message) {
  const box = $("#result");
  box.className = `result ${kind}`;
  box.textContent = message;
  box.hidden = false;
  clearTimeout(resultTimer);
  resultTimer = setTimeout(() => { box.hidden = true; }, 7000);
}
$("#result").onclick = () => { $("#result").hidden = true; };

// Messages of organizers are shown over the map, others only as a number in the navigation.
const inbox = navInbox({ onNew: (m) => {
  if (m.team_id !== 0) return; // not from organizers
  $("#announcement").textContent = `★ ${m.text}`;
  $("#announcement").hidden = false;
  navigator.vibrate?.([200, 100, 200]);
}, onDenied: chooseTeam });
$("#announcement").onclick = () => { $("#announcement").hidden = true; };

async function loadGame() {
  game = await api("GET", "/api/game");
  const mine = game.teams.find((t) => t.id === team);
  if (team && !mine) return chooseTeam();
  showTeam(mine);
  graph.setGame(game);
  if (team) askKiller();
}

// After a revival the player is asked who killed them. The question waits for the answer even if
// the page is closed, for as long as the server would accept it.
const KILLER_DELAY = 10 * 60 * 1000;

function askKiller() {
  const revival = JSON.parse(localStorage.getItem("revival") || "null");
  if (!revival || !game) return;
  if (revival.team !== team || Date.now() - revival.at > KILLER_DELAY) {
    localStorage.removeItem("revival");
    return;
  }
  const dialog = $("#killer-dialog");
  const answer = async (killer) => {
    dialog.close(); // removes the question
    if (!killer) return;
    try {
      await api("POST", "/api/scan/killer", { scan_id: revival.scan, killer }, 8000);
      showResult("info", "Díky, zapsáno do statistik.");
    } catch (error) {
      if (error.status && error.status < 500) return showResult("error", error.message);
      localStorage.setItem("revival", JSON.stringify(revival)); // no signal, so ask again
      askKiller();
      showResult("error", error.message);
    }
  };
  $("#killers").replaceChildren(...game.teams.filter((t) => t.id !== team).map((t) =>
    el("button", { type: "button", className: "button team", style: `background:${t.color};color:${inkOn(t.color)}`, onclick: () => answer(t.id) }, t.name)),
  el("button", { type: "button", className: "button", onclick: () => answer(0) }, "Nevím"));
  dialog.onclose = () => localStorage.removeItem("revival");
  if (!dialog.open) dialog.showModal();
}

async function onState(state) {
  if (state.version !== game?.version) {
    if (loading) return;
    loading = true;
    try {
      await loadGame();
    } catch {
      return; // the next state tries it again
    } finally {
      loading = false;
    }
  }
  showTimer(state);
  $("#paused").hidden = state.phase !== "paused";
  inbox.update(state);
  showScores($("#scores"), game, state.points);
  showSieges($("#sieges"), game, state.nodes);
  graph.setState(state.nodes);
}

let scans;
const submit = (code) => scans.add(team, code);

// Scanning inside of the page

let reader;
async function stopScanner() {
  const r = reader;
  reader = null;
  $("#scanner").close();
  try {
    await r?.stop();
    r?.clear();
  } catch {
    // it was not running yet
  }
}

async function startScanner() {
  const status = $("#scanner-status");
  if (needsHttps("Kameru")) {
    status.textContent = `${needsHttps("Kameru")} Zadej kód ručně.`;
    $("#scanner").showModal();
    return;
  }
  status.textContent = "Namiř kameru na kód stanoviště.";
  $("#scanner").showModal();
  // Both types are always read, whichever is printed now, as there can be older labels.
  const { QR_CODE, AZTEC } = Html5QrcodeSupportedFormats;
  const r = new Html5Qrcode("reader", { formatsToSupport: [QR_CODE, AZTEC], verbose: false });
  reader = r;
  try {
    const read = (text) => {
      if (reader !== r) return; // already read
      stopScanner();
      submit(text);
    };
    const readTilted = (await needsTurning()) ? tiltedReader("reader-tilted") : null;
    await r.start({ facingMode: "environment" }, { fps: 10 }, read, async () => {
      const video = readTilted && $("#reader video");
      const text = video && await readTilted(video);
      if (text) read(text);
    });
    if (reader !== r) r.stop().catch(() => {}); // closed while the camera was starting
  } catch {
    status.textContent = "Kameru se nepodařilo spustit. Povol k ní přístup, nebo zadej kód ručně.";
  }
}

function openManual() {
  $("#code").value = "";
  $("#manual-dialog").showModal();
}

$("#scan").onclick = startScanner;
$("#scanner-close").onclick = stopScanner;
$("#scanner").oncancel = stopScanner;
$("#scanner-manual").onclick = () => { stopScanner(); openManual(); };
$("#manual").onclick = openManual;
$("#manual-close").onclick = () => $("#manual-dialog").close();
$("#manual-form").onsubmit = (event) => {
  event.preventDefault();
  $("#manual-dialog").close();
  submit($("#code").value);
};

// play is what observers do not have: scanning and the location.
function play() {
  $("#actions").hidden = $("#locate").hidden = false;
  let locationError = "";
  scans = new ScanQueue({
    onResult: (kind, message, scan) => {
      if (kind === "revived") {
        localStorage.setItem("revival", JSON.stringify({ scan, team, at: Date.now() }));
        askKiller();
      }
      showResult(kind, message);
      navigator.vibrate?.({ error: 400, info: 80 }[kind] || [80, 60, 160]);
    },
    onWaiting: (count) => { $("#waiting").hidden = !count; },
    onDenied: (code) => { // the scan is sent after choosing the team again
      myTeam.set(0);
      location.replace(`/?c=${encodeURIComponent(code.split("/").pop())}`);
    },
  });
  graph.follow((coords) => scans.located(coords), (message) => { locationError = message; });
  $("#locate").onclick = () => {
    if (graph.me) graph.map.setView(graph.me.getLatLng(), Math.max(graph.map.getZoom(), 17));
    else showResult("error", locationError || "Poloha se ještě zjišťuje.");
  };

  // The code was scanned by the camera application, which opened this page.
  const code = location.pathname.match(/^\/c\/(.+)$/);
  if (code) {
    history.replaceState(null, "", "/map"); // so that reloading does not send it again
    submit(decodeURIComponent(code[1]));
  }
}

if (!team && location.pathname.startsWith("/c/")) {
  chooseTeam(); // the scan needs a team
} else {
  showNav();
  graph = new GraphMap($("#map"), { myTeam: team });
  if (team) play();
  listen(onState, (online) => { $("#offline").hidden = online; });
}
