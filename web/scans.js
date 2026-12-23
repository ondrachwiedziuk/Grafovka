// ScanQueue sends scans to the server. Without a signal it keeps them and tries again. Every scan
// has an id, so the server recognizes one which it already has.
import { api, myName } from "./common.js";

const KEEP = 5 * 60 * 1000; // after this time the player is probably somewhere else
const RETRY = 3000;
const FRESH = 15000; // how old the location can be, and how long to wait for it

export class ScanQueue {
  // onResult gets a kind, a message and the id of the scan, onWaiting the number of scans which were not sent, and
  // onDenied the code which needs the password of the team first.
  constructor({ onResult, onWaiting, onDenied }) {
    Object.assign(this, { onResult, onWaiting, onDenied });
    window.addEventListener("online", () => this.send());
    setTimeout(() => this.send()); // left from the last time
  }

  get waiting() {
    return JSON.parse(localStorage.getItem("scans") || "[]");
  }

  set waiting(scans) {
    localStorage.setItem("scans", JSON.stringify(scans));
  }

  add(team, code) {
    const now = Date.now();
    this.waiting = [...this.waiting, {
      at: now,
      team_id: team,
      code,
      scan_id: `${now}-${Math.random().toString(36).slice(2)}`,
      player: myName.get(),
      location: this.fix && now - this.fix.at < FRESH ? this.fix : null,
    }];
    this.send();
  }

  // located is told where the phone is.
  located(coords) {
    this.fix = { lat: coords.latitude, lon: coords.longitude, accuracy: coords.accuracy, at: Date.now() };
    this.sendLocation();
  }

  // sendLocation adds the location to a scan which was sent without it. That is usual when the
  // page has just been opened by the camera application.
  sendLocation() {
    if (!this.missing || !this.fix) return;
    if (Math.abs(this.fix.at - this.missing.at) < FRESH) {
      const { lat, lon, accuracy } = this.fix;
      api("POST", "/api/scan/location", { scan_id: this.missing.scan_id, lat, lon, accuracy }).catch(() => {});
    }
    this.missing = null;
  }

  async send() {
    if (this.sending) return;
    this.sending = true;
    clearTimeout(this.timer);
    for (let scan; (scan = this.waiting[0]);) {
      if (Date.now() - scan.at > KEEP) {
        this.done(scan);
        this.onResult("error", "Sken se 5 minut nepodařilo odeslat, naskenuj kód znovu.");
        continue;
      }
      try {
        const result = await api("POST", "/api/scan", scan, 8000);
        this.done(scan);
        if (!scan.location && result.kind !== "info") {
          this.missing = scan;
          this.sendLocation(); // it could have come in the meantime
        }
        this.onResult(result.kind, result.message, scan.scan_id);
      } catch (error) {
        if (error.status && error.status < 500) { // refused, so trying again would not help
          this.done(scan);
          if (error.status === 401) return this.onDenied(scan.code);
          this.onResult("error", error.message);
          continue;
        }
        this.timer = setTimeout(() => this.send(), RETRY);
        break;
      }
    }
    this.sending = false;
    this.onWaiting(this.waiting.length);
  }

  done(scan) {
    this.waiting = this.waiting.filter((s) => s.scan_id !== scan.scan_id);
  }
}
