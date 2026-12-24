import { $, api, el, inkOn, myName, myTeam } from "./common.js";

$("#name").value = myName.get();
$("#name").oninput = () => myName.set($("#name").value);

// Someone scanned a node with the camera application before choosing a team.
const code = new URLSearchParams(location.search).get("c");
if (code) $("#intro").textContent = "Vyber si svůj tým, kód se pak odešle";

// Without a team the player is an observer, who only watches.
$("#observe").onclick = () => myTeam.set(0);

const next = code ? `/c/${encodeURIComponent(code)}` : "/map";
let chosen;

function askPassword(team) {
  chosen = team;
  $("#password-title").textContent = team.name;
  $("#password").value = "";
  $("#password-error").hidden = true;
  $("#password-dialog").showModal();
}

$("#password-close").onclick = () => $("#password-dialog").close();
$("#password-form").onsubmit = async (event) => {
  event.preventDefault();
  $("#password-error").hidden = true;
  try {
    await api("POST", "/api/login", { team_id: chosen.id, password: $("#password").value });
    myTeam.set(chosen.id);
    location.href = next;
  } catch (error) {
    $("#password-error").textContent = error.message;
    $("#password-error").hidden = false;
  }
};

try {
  const game = await api("GET", "/api/game");
  $("#teams").replaceChildren(...game.teams.map((t) =>
    el("a", {
      className: "button team" + (t.id === myTeam.get() ? " mine" : ""),
      style: `background:${t.color};color:${inkOn(t.color)}`,
      href: next,
      onclick: (event) => {
        if (t.locked && t.id !== myTeam.get()) { // my team knows me, or it sends me back here
          event.preventDefault();
          askPassword(t);
        } else {
          myTeam.set(t.id);
        }
      },
    }, t.name)));
  if (!game.teams.length) $("#intro").textContent = "Zatím tu nejsou žádné týmy.";
  if (game.feedback_url) {
    $("#feedback").href = game.feedback_url;
    $("#feedback").hidden = false;
  }
} catch (error) {
  $("#error").textContent = error.message;
  $("#error").hidden = false;
}
