import { $, api, inkOn, listen, myName, myTeam, setBadge, showNav, showTimer, el, toast } from "./common.js";
import { navInbox, showMessages } from "./messages.js";

const team = myTeam.get();
let game;
let room = 0;

const inbox = navInbox({ onChange: show, onDenied: () => location.replace("/") });

function show() {
  if (!game) return;
  if (!document.hidden) inbox.markRead(room);
  $("#rooms").replaceChildren(...[[0, "Všichni"], [team, "Můj tým"]].map(([id, name]) => {
    const badge = el("span", { className: "badge" });
    setBadge(badge, inbox.unread(id));
    return el("button", { type: "button", "aria-pressed": id === room, onclick: () => { room = id; show(); } }, name, badge);
  }));
  $("#room-note").textContent = room === 0
    ? "Vidí všechny týmy i organizátoři. Tady se ptej na hru."
    : game.teams.find((t) => t.id === team)?.locked ? "Vidí jen tvůj tým a organizátoři."
      : "Vidí tvůj tým a organizátoři. Tým nemá heslo, tak sem nepiš nic tajného.";
  setBadge($("#nav [data-badge]"), inbox.unread());
  showMessages($("#messages"), inbox, room, game.teams);
}

function showName() {
  $("#name-label").textContent = myName.get() ? `Píšeš jako ${myName.get()}.` : "Nemáš přezdívku.";
}

function askName() {
  $("#name").value = myName.get();
  $("#name-dialog").showModal();
}

$("#rename").onclick = askName;
$("#name-form").onsubmit = (event) => {
  event.preventDefault();
  myName.set($("#name").value);
  showName();
  if (myName.get()) $("#name-dialog").close();
};

$("#message-form").onsubmit = async (event) => {
  event.preventDefault();
  if (!myName.get()) return askName();
  const text = $("#text").value;
  $("#text").value = "";
  try {
    await api("POST", "/api/messages", { team_id: team, team_only: room !== 0, author: myName.get(), text });
  } catch (error) {
    if (error.status === 401) return location.replace("/");
    $("#text").value = text; // so that it is not lost
    toast(error.message);
  }
};

let loading = false;
if (!team) {
  location.replace("/");
} else {
  showNav();
  showName();
  document.addEventListener("visibilitychange", show);
  listen(async (state) => {
    if (state.version !== game?.version) {
      if (loading) return;
      loading = true;
      try {
        game = await api("GET", "/api/game");
      } catch {
        return;
      } finally {
        loading = false;
      }
      const mine = game.teams.find((t) => t.id === team);
      if (!mine) return location.replace("/");
      $("#team-name").textContent = mine.name;
      $("#header").style.background = mine.color;
      $("#header").style.color = inkOn(mine.color);
      show();
    }
    showTimer(state);
    inbox.update(state);
  }, (online) => { $("#offline").hidden = online; });
}
