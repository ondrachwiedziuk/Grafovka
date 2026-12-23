// The big screen for a projector. It shows what players can see, even if the admin is logged in.
import { $, PHASES, api, el, listen, showSieges, showTimer, swatch } from "./common.js";
import { GraphMap } from "./graph.js";
import { Inbox } from "./messages.js";

let game;
let loading = false;
const graph = new GraphMap($("#map"), { names: true });
const inbox = new Inbox({ onChange: () => {
  const last = inbox.room(0).filter((m) => m.team_id === 0).at(-1);
  $("#announcement").hidden = !last;
  $("#announcement").textContent = last?.text || "";
} });

listen(async (state) => {
  if (state.version !== game?.version) {
    if (loading) return;
    loading = true;
    try {
      game = await api("GET", "/api/game");
      graph.fitted = false;
      graph.setGame(game);
    } catch {
      return;
    } finally {
      loading = false;
    }
  }
  $("#phase").textContent = PHASES[state.phase];
  showTimer(state);
  $("#hidden-scores").hidden = !!state.points;
  const count = (id) => state.nodes.filter((n) => n.team === id).length;
  const teams = game.teams.map((t) => ({ ...t, points: state.points?.[t.id], nodes: count(t.id) }));
  if (state.points) teams.sort((a, b) => b.points - a.points || a.id - b.id);
  $("#table").replaceChildren(...teams.map((t) => el("tr", {},
    el("td", {}, swatch(t.color), t.name),
    el("td", { className: "num muted" }, `${t.nodes} st.`),
    el("td", { className: "num points" }, t.points === undefined ? "" : String(t.points)))));
  showSieges($("#sieges"), game, state.nodes);
  graph.setState(state.nodes);
  inbox.update(state);
}, (online) => { $("#offline").hidden = online; }, "player");

new ResizeObserver(() => graph.fit()).observe($("#map"));

// Keep the screen on, where the browser can do it.
const awake = () => { if (!document.hidden) navigator.wakeLock?.request("screen").catch(() => {}); };
document.addEventListener("visibilitychange", awake);
awake();
