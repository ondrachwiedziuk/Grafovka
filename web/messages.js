// Messages between players and organizers. Room 0 is for everybody, others are for one team.
import { $, api, clockTime, el, myName, myTeam, setBadge, swatch } from "./common.js";

// Inbox keeps the messages and remembers which ones were read.
export class Inbox {
  // onChange is called when anything changes, onNew with each message which has just come, and
  // onDenied when the player is not in the team any more.
  constructor({ admin = false, onChange = () => {}, onNew = () => {}, onDenied = () => {} } = {}) {
    Object.assign(this, { admin, onChange, onNew, onDenied });
    this.messages = [];
    this.storage = admin ? "read-admin" : "read";
    this.read = JSON.parse(localStorage.getItem(this.storage) || "{}");
  }

  // update loads the messages if the state says that there is something new.
  async update(state) {
    const team = myTeam.get();
    const rooms = this.admin ? Object.keys(state.messages) : [0, team];
    const versions = rooms.map((r) => `${r}:${state.messages[r] || 0}`).join();
    if (versions === this.versions || this.loading) return;
    this.loading = true;
    try {
      this.messages = await api("GET", this.admin ? "/api/admin/messages" : `/api/messages?team=${team}`);
      this.versions = versions;
    } catch (error) {
      if (error.status === 401 && !this.admin) { // the password has changed, or the team was deleted
        myTeam.set(0);
        this.onDenied();
      }
      return; // the next state tries it again
    } finally {
      this.loading = false;
    }
    const newest = Math.max(0, ...this.messages.map((m) => m.id));
    if (this.newest !== undefined) {
      for (const m of this.messages) if (m.id > this.newest && !this.mine(m)) this.onNew(m);
    }
    this.newest = Math.max(this.newest || 0, newest);
    this.onChange();
  }

  mine(m) {
    return this.admin ? m.team_id === 0 : m.team_id !== 0 && m.team_id === myTeam.get() && m.author === myName.get();
  }

  room(id) {
    return this.messages.filter((m) => m.room === id);
  }

  // unread counts new messages in a room, or in all of them.
  unread(room) {
    return this.messages.filter((m) => (room === undefined || m.room === room) && m.id > (this.read[m.room] || 0) && !this.mine(m)).length;
  }

  markRead(room) {
    const last = this.room(room).at(-1)?.id || 0;
    if (last <= (this.read[room] || 0)) return;
    this.read[room] = last;
    localStorage.setItem(this.storage, JSON.stringify(this.read));
  }
}

// navInbox shows the number of unread messages in the navigation.
export function navInbox(options = {}) {
  const inbox = new Inbox({ ...options, onChange: () => {
    setBadge($("#nav [data-badge]"), inbox.unread());
    options.onChange?.();
  } });
  return inbox;
}

// showMessages fills the list with messages of the room. If remove is given, they can be deleted.
export function showMessages(list, inbox, room, teams, remove) {
  const atEnd = list.dataset.room !== String(room) || list.scrollHeight - list.scrollTop - list.clientHeight < 80;
  list.dataset.room = room;
  const messages = inbox.room(room);
  list.replaceChildren(...messages.map((m) => {
    const team = teams.find((t) => t.id === m.team_id);
    const author = el("div", { className: "author" }, m.team_id === 0 ? "★ " : swatch(team?.color || "#888"),
      el("b", {}, m.author), el("span", { className: "muted" }, ` ${team && room === 0 ? `${team.name}, ` : ""}${clockTime(m.timestamp)}`));
    if (remove) {
      author.append(el("button", { type: "button", className: "small", onclick: () => remove(m) }, "Smazat"));
    }
    return el("li", { className: (m.team_id === 0 ? "organizer" : "") + (inbox.mine(m) ? " mine" : "") }, author, el("div", { className: "text" }, m.text));
  }));
  if (!messages.length) list.append(el("li", { className: "muted" }, "Zatím tu nic není."));
  if (atEnd) list.scrollTop = list.scrollHeight;
}
