import { $, api, clock, el, listen, myTeam, showNav, swatch } from "./common.js";
import { TeamChart, valueAt } from "./chart.js";
import { GraphMap } from "./graph.js";
import { navInbox } from "./messages.js";

const slider = $("#time");
let stats;
let points; // team id -> [[time, points], ...]
let kills; // the same with players killed by the team
let deaths; // and with players of the team who were killed
let showDeaths = false;
let pointChart;
let killChart;
let graph;
let playing = false;

function nodesAt(time) {
  const nodes = new Map(stats.nodes.map((n) => [n.id, { id: n.id, team: 0, attacker: 0 }]));
  for (const [at, node, team, attacker] of stats.changes) {
    if (at > time) break;
    nodes.set(node, { id: node, team, attacker });
  }
  return [...nodes.values()];
}

function showTime(time) {
  slider.value = time;
  const text = clock(time);
  $("#time-label").textContent = text;
  $("#table-time").textContent = text;
  slider.setAttribute("aria-valuetext", text);
  pointChart.setTime(time);
  killChart.setTime(time);
  const nodes = nodesAt(time);
  graph.setState(nodes);
  const rows = stats.teams.map((t) => ({
    ...t,
    points: valueAt(points.get(t.id), time),
    nodes: nodes.filter((n) => n.team === t.id).length,
    kills: valueAt(kills.get(t.id), time),
    revivals: valueAt(deaths.get(t.id), time),
  })).sort((a, b) => b.points - a.points || a.id - b.id);
  $("#table").replaceChildren(...rows.map((t, i) => el("tr", {},
    el("td", {}, `${i + 1}.`), el("td", {}, swatch(t.color), t.name),
    el("td", { className: "num" }, el("b", {}, String(t.points))), el("td", { className: "num" }, String(t.nodes)),
    el("td", { className: "num" }, String(t.kills)), el("td", { className: "num" }, String(t.revivals)))));
}

function setPlaying(value) {
  playing = value;
  $("#play").textContent = playing ? "Pozastavit" : "Přehrát";
  if (!playing) return;
  let time = Number(slider.value) >= stats.until ? 0 : Number(slider.value);
  let last;
  const frame = (now) => {
    if (!playing) return;
    time += ((now - (last ?? now)) / 1000) * Number($("#speed").value);
    last = now;
    showTime(Math.min(Math.floor(time), stats.until));
    if (time >= stats.until) setPlaying(false);
    else requestAnimationFrame(frame);
  };
  requestAnimationFrame(frame);
}

const series = (values) => stats.teams.map((t) => ({ name: t.name, color: t.color, steps: values.get(t.id) }));

// showKills draws kills made by teams, or how many times they were killed.
function showKills() {
  $("#show-kills").setAttribute("aria-pressed", !showDeaths);
  $("#show-deaths").setAttribute("aria-pressed", showDeaths);
  const unknown = stats.revivals.filter(([, , killer]) => !killer).length;
  $("#kill-note").textContent = showDeaths ? "Kolikrát se hráči týmu oživili na své základně."
    : `Kolik hráčů tým zabil, podle odpovědí při oživení.${unknown ? ` Bez odpovědi: ${unknown}.` : ""}`;
  killChart.setData(series(showDeaths ? deaths : kills), stats.until);
}
$("#show-kills").onclick = () => { showDeaths = false; showKills(); };
$("#show-deaths").onclick = () => { showDeaths = true; showKills(); };

// sums adds up changes [[time, team, number], ...] for each team.
function sums(changes) {
  const result = new Map(stats.teams.map((t) => [t.id, []]));
  for (const [time, team, number] of changes) {
    const list = result.get(team);
    const total = (list.at(-1)?.[1] || 0) + number;
    if (list.at(-1)?.[0] === time) list.at(-1)[1] = total;
    else list.push([time, total]);
  }
  return result;
}

// load gets the history and shows it, or says why it cannot.
async function load() {
  try {
    await loadStats();
    $("#export").hidden = false;
  } catch (error) {
    if (stats && error.status !== 403) return; // keep what is there, it is tried again
    stats = null; // hidden by the admin
    $("#archive-label").hidden = true;
    setPlaying(false);
    $("#content").hidden = $("#export").hidden = true;
    $("#empty").textContent = error.message;
    $("#empty").hidden = false;
  }
}

// The address can say which archived game to show.
let archive = Number(new URLSearchParams(location.search).get("archive")) || 0;

async function loadArchives() {
  const list = await api("GET", "/api/archive");
  $("#archive").replaceChildren(new Option("Aktuální", 0), ...list.map((a) => new Option(a.name, a.id)));
  $("#archive").value = archive;
  $("#archive-label").hidden = !list.length;
}

$("#archive").onchange = () => {
  archive = Number($("#archive").value);
  history.replaceState(null, "", archive ? `/stats?archive=${archive}` : "/stats");
  setPlaying(false);
  stats = null;
  if (graph) graph.fitted = false; // it may be elsewhere
  load();
};

async function loadStats() {
  if ($("#archive-label").hidden) await loadArchives();
  const query = archive ? `?archive=${archive}` : "";
  $("#export-link").href = `/api/export${query}`;
  const atEnd = !stats || Number(slider.value) >= stats.until;
  const fresh = await api("GET", `/api/stats${query}`);
  const newSettings = fresh.version !== stats?.version;
  stats = fresh;
  const started = !["unset", "waiting"].includes(stats.phase);
  $("#empty").textContent = "Hra ještě nezačala, zatím tu nic není.";
  $("#empty").hidden = started;
  $("#content").hidden = !started;
  if (!started) return;

  points = sums(stats.scores);
  // A kill is known only when the killed player is revived at the base and tells who did it.
  deaths = sums(stats.revivals.map(([time, team]) => [time, team, 1]));
  kills = sums(stats.revivals.filter(([, , killer]) => stats.teams.some((t) => t.id === killer)).map(([time, , killer]) => [time, killer, 1]));
  pointChart ??= new TeamChart($("#chart"), { label: "Graf bodů týmů v čase, hodnoty jsou v tabulce níže" });
  killChart ??= new TeamChart($("#kill-chart"), { label: "Graf zabití týmů v čase, hodnoty jsou v tabulce níže", apart: true });
  graph ??= new GraphMap($("#map"), { myTeam: myTeam.get() });
  if (newSettings) graph.setGame(stats);
  slider.max = stats.until;
  pointChart.setData(series(points), stats.until);
  showKills();
  if (!playing) showTime(atEnd ? stats.until : Number(slider.value));
}

showNav();
const inbox = navInbox();
listen((state) => inbox.update(state));
$("#play").onclick = () => setPlaying(!playing);
slider.oninput = () => {
  setPlaying(false);
  showTime(Number(slider.value));
};
load();
// During the game new things keep coming.
setInterval(() => {
  if (!document.hidden && !playing && !(stats && archive) && stats?.phase !== "ended") load();
}, 10000);
