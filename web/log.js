// The event log for the admin: suspicious scans, and deleting of one scan with its consequences.
import { $, api, clock, clockTime, el, swatch } from "./common.js";

const KINDS = {
  siege: "začal obléhat",
  interrupted: "přerušil obléhání a začal obléhat",
  defended: "ubránil",
  revived: "oživení na základně",
  cancelled: "obléhání zrušeno, útočník ztratil spojení se základnou",
  nothing: "bez účinku",
};

function distanceText(entry) {
  if (entry.team_id === 0) return "";
  if (entry.distance === undefined) return "bez polohy";
  return `${Math.round(entry.distance)} m od stanoviště (přesnost GPS ±${Math.round(entry.accuracy)} m)`;
}

export class Log {
  // remove deletes an entry on the server and returns whether it was done.
  constructor(remove) {
    this.remove = remove;
    this.entries = [];
    $("#log-suspicious").onchange = () => this.show();
    $("#entry-close").onclick = () => $("#entry-dialog").close();
    $("#entry-delete").onclick = async () => {
      $("#entry-delete").disabled = true;
      if (await this.remove(this.open.id)) $("#entry-dialog").close();
      $("#entry-delete").disabled = false;
    };
  }

  async load(game) {
    this.game = game;
    this.entries = await api("GET", "/api/admin/log");
    this.show();
  }

  team(id) { return this.game.teams.find((t) => t.id === id); }

  teamName(id) { return id ? this.team(id)?.name || "?" : "nikdo"; }

  node(id) { return this.game.nodes.find((n) => n.id === id)?.name || "?"; }

  describe(entry) {
    const team = this.team(entry.team_id);
    return el("span", {}, el("b", {}, this.node(entry.node_id)), " – ", ...(team ? [swatch(team.color), `${team.name} `] : []), KINDS[entry.kind],
      entry.killer ? `, zabil ho tým ${this.teamName(entry.killer)}` : "");
  }

  show() {
    const suspicious = this.entries.filter((e) => e.suspicious);
    $("#log-count").textContent = `Skenů: ${this.entries.filter((e) => e.team_id).length}, z toho dál než 10 m: ${suspicious.length}. GPS bývá nepřesná, je to jen upozornění.`;
    const shown = ($("#log-suspicious").checked ? suspicious : this.entries).toReversed();
    $("#log-list").replaceChildren(...shown.map((entry) => el("button", {
      type: "button", className: "item entry", disabled: entry.team_id === 0, onclick: () => this.openEntry(entry),
    },
    el("span", { className: "entry-time" }, clock(entry.time)),
    el("span", { className: "entry-text" }, this.describe(entry),
      el("span", { className: "muted" }, [entry.player, distanceText(entry)].filter(Boolean).join(", "))),
    entry.suspicious ? el("span", { className: "warning", title: "Dál než 10 m" }, "⚠") : null)));
    if (!shown.length) $("#log-list").append(el("p", { className: "muted" }, "Zatím tu nic není."));
  }

  // openEntry tells what would change without the entry before it can be deleted.
  async openEntry(entry) {
    this.open = entry;
    $("#entry-title").replaceChildren(this.describe(entry));
    $("#entry-detail").textContent = [`Čas hry ${clock(entry.time)} (${clockTime(entry.timestamp)})`, entry.player, distanceText(entry)].filter(Boolean).join(", ");
    $("#entry-effect").replaceChildren(el("p", { className: "muted" }, "Počítám…"));
    $("#entry-delete").disabled = true;
    if (!$("#entry-dialog").open) $("#entry-dialog").showModal();
    let effect;
    try {
      effect = await api("GET", `/api/admin/log/${entry.id}/effect`);
    } catch (error) {
      $("#entry-effect").replaceChildren(el("p", { className: "error" }, error.message));
      return;
    }
    if (this.open !== entry) return;
    $("#entry-delete").disabled = false;
    $("#entry-effect").replaceChildren(...this.effect(effect));
  }

  effect({ points, owners, sieges, removed }) {
    const list = (title, items) => (items.length ? [el("h3", {}, title), el("ul", {}, ...items.map((i) => el("li", {}, i)))] : []);
    const signed = (n) => (n > 0 ? `+${n}` : `−${-n}`);
    const out = [
      ...list("Body", Object.entries(points).map(([id, [a, b]]) => `${this.teamName(Number(id))}: ${a} → ${b} (${signed(b - a)})`)),
      ...list("Kdo teď drží stanoviště", Object.entries(owners).map(([id, [a, b]]) => `${this.node(Number(id))}: ${this.teamName(a)} → ${this.teamName(b)}`)),
      ...list("Kdo teď obléhá", Object.entries(sieges).map(([id, [a, b]]) => `${this.node(Number(id))}: ${this.teamName(a)} → ${this.teamName(b)}`)),
      ...list("Smažou se i pozdější skeny, ke kterým by tým neměl spojení", removed.map((e) => `${clock(e.time)} ${this.node(e.node_id)} – ${this.teamName(e.team_id)}`)),
    ];
    if (!out.length) return [el("p", {}, "Na body ani mapu to teď nemá vliv.")];
    return [...out, el("p", { className: "muted" }, "Hra se přepočítá, jako by sken nikdy nebyl. Skeny, které aplikace tehdy odmítla, se neobnoví.")];
  }
}
