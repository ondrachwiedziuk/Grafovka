// GraphMap draws the game on a map: nodes in the color of their owner, connected by edges.

import { needsHttps } from "./common.js";

const NEUTRAL = "#ffffff";
const NAMES_FROM_ZOOM = 17;

export class GraphMap {
  // With names, the names of nodes are always shown.
  constructor(element, { onNode, onClick, myTeam = 0, names: always = false } = {}) {
    this.onNode = onNode;
    this.myTeam = myTeam;
    this.map = L.map(element, { zoomSnap: 0.5 }).setView([49.8, 15.5], 7);
    L.tileLayer("https://tile.openstreetmap.org/{z}/{x}/{y}.png", {
      maxZoom: 20,
      maxNativeZoom: 19,
      attribution: '&copy; <a href="https://www.openstreetmap.org/copyright">OpenStreetMap</a>',
    }).addTo(this.map);
    ["area", "edges", "nodes"].forEach((name, i) => {
      this.map.createPane(name).style.zIndex = 390 + 10 * i;
    });
    if (onClick) this.map.on("click", (event) => onClick(event.latlng));
    const names = () => element.classList.toggle("names", always || this.map.getZoom() >= NAMES_FROM_ZOOM);
    this.map.on("zoomend", names);
    names();
    this.layers = L.layerGroup().addTo(this.map);
    this.fitted = false;
  }

  // setGame draws nodes and edges again. Call it when the settings change.
  setGame(game) {
    this.game = game;
    this.layers.clearLayers();
    this.nodes = new Map();
    this.edges = [];
    this.selected = 0;
    this.colors = new Map(game.teams.map((t) => [t.id, t.color]));
    this.bases = new Map(game.teams.filter((t) => t.base_id).map((t) => [t.base_id, t.id]));
    const position = new Map(game.nodes.map((n) => [n.id, [n.lat, n.lon]]));

    this.area = L.polygon([], { pane: "area", color: "#7c5cd6", weight: 2, fillOpacity: 0.15, interactive: false }).addTo(this.layers);
    this.setArea(game.play_area);
    for (const n of game.nodes) {
      for (const other of n.neighbors.filter((id) => id > n.id)) {
        const line = [position.get(n.id), position.get(other)];
        L.polyline(line, { pane: "edges", color: "#333", weight: 6, interactive: false }).addTo(this.layers);
        const inner = L.polyline(line, { pane: "edges", color: NEUTRAL, weight: 4, interactive: false }).addTo(this.layers);
        this.edges.push({ a: n.id, b: other, inner });
      }
      const marker = L.circleMarker(position.get(n.id), { pane: "nodes", bubblingMouseEvents: false }).addTo(this.layers);
      marker.bindTooltip(document.createTextNode(n.name), { permanent: true, direction: "top", offset: [0, -10], className: "node-name" });
      marker.on("click", () => {
        this.showName(n.id);
        this.onNode?.(n.id);
      });
      this.nodes.set(n.id, marker);
    }
    this.setState(game.nodes.map((n) => ({ id: n.id, team: this.bases.get(n.id) || 0, attacker: 0 })));
    if (!this.fitted) this.fit();
  }

  // setArea draws the area where players should stay, a list of [lat, lon] or nothing.
  setArea(corners) {
    this.area.setLatLngs(corners || []);
  }

  fit() {
    this.map.invalidateSize();
    const places = [...this.game?.nodes.map((n) => [n.lat, n.lon]) || [], ...this.game?.play_area || []];
    if (!places.length || !this.map.getSize().x) return;
    this.map.fitBounds(places, { padding: [24, 24], maxZoom: 18 });
    this.fitted = true;
  }

  // setState colors the nodes, which are a list of {id, team, attacker}.
  setState(nodes) {
    const owners = new Map(nodes.map((n) => [n.id, n.team]));
    for (const n of nodes) {
      const marker = this.nodes.get(n.id);
      if (!marker) continue;
      const base = this.bases.get(n.id);
      let color = "#333";
      if (n.attacker) color = this.colors.get(n.attacker) || color;
      else if (base) color = base === this.myTeam ? "#0a7d2c" : "#a3151b";
      marker.setStyle({
        color: this.selected === n.id ? "#e600e6" : color,
        weight: n.attacker ? 6 : base || this.selected === n.id ? 4 : 2,
        fillColor: this.colors.get(n.team) || NEUTRAL,
        fillOpacity: 0.95,
      });
      marker.setRadius(base ? 16 : 11);
      marker.getElement()?.classList.toggle("attacked", !!n.attacker);
    }
    for (const e of this.edges) {
      const owner = owners.get(e.a);
      e.inner.setStyle({ color: (owner && owner === owners.get(e.b) && this.colors.get(owner)) || NEUTRAL });
    }
    this.state = nodes;
  }

  select(id) {
    this.selected = id;
    this.setState(this.state);
  }

  showName(id) {
    this.nodes.forEach((marker, other) => marker.getTooltip().getElement()?.classList.toggle("shown", other === id));
  }

  // follow shows where the player is, and tells it to onPlace. Errors go to onError.
  follow(onPlace, onError) {
    if (needsHttps("Polohu")) return onError(needsHttps("Polohu"));
    if (!navigator.geolocation) return onError("Prohlížeč neumí zjistit polohu.");
    navigator.geolocation.watchPosition(({ coords }) => {
      onPlace(coords);
      const place = [coords.latitude, coords.longitude];
      if (!this.me) {
        this.accuracy = L.circle(place, { radius: coords.accuracy, color: "#1e90ff", weight: 1, fillOpacity: 0.12, interactive: false }).addTo(this.map);
        this.me = L.circleMarker(place, { radius: 7, color: "#fff", weight: 2, fillColor: "#1e90ff", fillOpacity: 1, interactive: false }).addTo(this.map);
      }
      this.me.setLatLng(place);
      this.accuracy.setLatLng(place).setRadius(coords.accuracy);
    }, (error) => {
      onError(error.code === error.PERMISSION_DENIED ? "Povol prohlížeči přístup k poloze." : "Polohu se nepodařilo zjistit.");
    }, { enableHighAccuracy: true, maximumAge: 5000 });
  }
}
