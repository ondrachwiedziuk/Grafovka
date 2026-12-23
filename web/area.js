// Editing of the play area on the admin's map. The polygon itself is drawn by GraphMap, here are
// the handles: corners, and smaller ones in the middle of the sides which make new corners.

const handle = (className) => L.divIcon({ className: `corner ${className}`, iconSize: [32, 32] });

// crosses says if the lines a–b and c–d cross.
function crosses(a, b, c, d) {
  const side = (p, q, r) => Math.sign((q[0] - p[0]) * (r[1] - p[1]) - (q[1] - p[1]) * (r[0] - p[0]));
  return side(a, b, c) * side(a, b, d) < 0 && side(c, d, a) * side(c, d, b) < 0;
}

// indexFor says where in the list a new corner belongs. Corners tapped one after another around
// the area go to the end. If the line from the last one would cross a side, the corner is
// probably a correction. Then it goes to the side which it makes longer the least, if possible
// to one where the area does not cross itself.
export function indexFor(corners, corner) {
  const { length } = corners;
  const next = (i) => corners[(i + 1) % length];
  const last = length - 1;
  if (!corners.some((c, i) => i < last && crosses(corners[last], corner, c, next(i)))) return length;
  const narrow = Math.cos((corner[0] * Math.PI) / 180); // a degree of longitude is shorter
  const distance = (a, b) => Math.hypot(a[0] - b[0], (a[1] - b[1]) * narrow);
  const cost = (i) => distance(corners[i], corner) + distance(corner, next(i)) - distance(corners[i], next(i));
  const fits = (i) => !corners.some((c, j) => j !== i
    && (crosses(corners[i], corner, c, next(j)) || crosses(corner, next(i), c, next(j))));
  const sides = [...corners.keys()].sort((a, b) => cost(a) - cost(b));
  return (sides.find(fits) ?? sides[0]) + 1;
}

export class AreaEditor {
  // onChange is called after each change of corners, which are a list of [lat, lon].
  constructor(graph, onChange) {
    this.graph = graph;
    this.onChange = onChange;
    this.corners = [];
    this.handles = L.layerGroup();
  }

  open(corners) {
    this.corners = corners.map((c) => [...c]);
    this.removed = null; // where a corner was just removed, the next one goes there
    this.handles.addTo(this.graph.map);
    this.graph.map.doubleClickZoom.disable(); // two quick taps are two corners
    this.show();
  }

  // close removes the handles; what was not saved is forgotten.
  close() {
    this.handles.remove();
    this.graph.map.doubleClickZoom.enable();
    this.graph.setArea(this.graph.game.play_area);
  }

  add({ lat, lng }) {
    const corner = [Number(lat.toFixed(6)), Number(lng.toFixed(6))];
    this.corners.splice(this.removed ?? indexFor(this.corners, corner), 0, corner);
    this.removed = null;
    this.show();
  }

  show() {
    this.handles.clearLayers();
    this.corners.forEach((corner, i) => {
      const marker = this.handle(corner, "", "Roh oblasti, klepnutím se odebere");
      marker.on("drag", () => this.move(i, marker));
      marker.on("dragend", () => this.show());
      marker.on("click", () => {
        this.corners.splice(i, 1);
        this.removed = i;
        this.show();
      });
    });
    if (this.corners.length >= 3) this.corners.forEach((corner, i) => this.showMiddle(corner, i));
    this.graph.setArea(this.corners);
    this.onChange();
  }

  showMiddle([lat, lon], i) {
    const next = this.corners[(i + 1) % this.corners.length];
    const marker = this.handle([(lat + next[0]) / 2, (lon + next[1]) / 2], "middle", "Přidat roh");
    const insert = () => {
      this.corners.splice(i + 1, 0, null);
      this.removed = null;
      this.move(i + 1, marker);
    };
    marker.on("dragstart", insert);
    marker.on("drag", () => this.move(i + 1, marker));
    marker.on("dragend", () => this.show());
    marker.on("click", () => {
      insert();
      this.show();
    });
  }

  handle(place, className, title) {
    return L.marker(place, { icon: handle(className), draggable: true, title, alt: title }).addTo(this.handles);
  }

  move(i, marker) {
    const { lat, lng } = marker.getLatLng();
    this.corners[i] = [Number(lat.toFixed(6)), Number(lng.toFixed(6))];
    this.graph.setArea(this.corners);
  }
}
