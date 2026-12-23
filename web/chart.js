// TeamChart draws a number of each team over time. It changes at once, so the lines are steps.
import { clock, el } from "./common.js";

const MARGIN = { top: 10, right: 12, bottom: 24, left: 40 };

function svg(tag, attributes, parent) {
  const e = document.createElementNS("http://www.w3.org/2000/svg", tag);
  for (const [key, value] of Object.entries(attributes)) e.setAttribute(key, value);
  parent?.append(e);
  return e;
}

// ticks returns about n round values from 0 to max.
function ticks(max, n, steps) {
  const step = steps.find((s) => max / s <= n) || steps.at(-1);
  return Array.from({ length: Math.floor(max / step) + 1 }, (_, i) => i * step);
}
const POINT_STEPS = [1, 2, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000, 10000, 20000, 50000];
const TIME_STEPS = [30, 60, 120, 300, 600, 900, 1800, 3600, 7200, 14400, 21600, 43200];

// valueAt finds the value of steps [[time, value], ...] at the given time.
export function valueAt(steps, time) {
  let low = 0;
  let high = steps.length;
  while (low < high) {
    const middle = (low + high) >> 1;
    if (steps[middle][0] <= time) low = middle + 1;
    else high = middle;
  }
  return low ? steps[low - 1][1] : 0;
}

export class TeamChart {
  // label describes the chart for screen readers. With apart, lines of equal values are drawn
  // next to each other, which is good for small numbers.
  constructor(box, { label, apart = false }) {
    Object.assign(this, { box, label, apart });
    this.tooltip = el("div", { className: "tooltip", hidden: true });
    new ResizeObserver(() => this.draw()).observe(box);
    box.addEventListener("pointermove", (event) => this.hover(event));
    box.addEventListener("pointerdown", (event) => this.hover(event));
    box.addEventListener("pointerleave", () => this.unhover());
  }

  // series is a list of {name, color, steps}, until is the last time in seconds.
  setData(series, until) {
    this.series = series;
    this.until = Math.max(until, 60);
    this.draw();
  }

  setTime(time) {
    this.time = time;
    if (this.cursor) this.moveLine(this.cursor, time);
  }

  moveLine(line, time) {
    line.setAttribute("x1", this.x(time));
    line.setAttribute("x2", this.x(time));
  }

  draw() {
    const { width, height } = this.box.getBoundingClientRect();
    if (!this.series || !width) return;
    const max = Math.max(5, ...this.series.map((s) => s.steps.at(-1)?.[1] || 0)) * 1.05;
    const right = width - MARGIN.right;
    const bottom = height - MARGIN.bottom;
    this.x = (t) => MARGIN.left + (t / this.until) * (right - MARGIN.left);
    this.y = (v) => bottom - (v / max) * (bottom - MARGIN.top);

    const root = svg("svg", { width, height, role: "img", "aria-label": this.label });
    for (const v of ticks(max, 5, POINT_STEPS)) {
      svg("line", { x1: MARGIN.left, x2: right, y1: this.y(v), y2: this.y(v), class: "grid" }, root);
      svg("text", { x: MARGIN.left - 6, y: this.y(v) + 4, "text-anchor": "end" }, root).textContent = v.toLocaleString("cs");
    }
    for (const t of ticks(this.until, width / 80, TIME_STEPS)) {
      svg("text", { x: this.x(t), y: height - 6, "text-anchor": t ? "middle" : "start" }, root).textContent = clock(t);
    }
    // A light casing keeps dark team colors visible on the dark background.
    // Lines apart from each other never reach the next whole number.
    const gap = this.apart ? Math.min(3.5, (this.y(0) - this.y(1)) / (this.series.length + 1)) : 0;
    const paths = this.series.map((s, i) => [s, this.path(s.steps, i * gap)]);
    for (const [, d] of paths) svg("path", { d, class: "casing" }, root);
    for (const [s, d] of paths) svg("path", { d, class: "series", stroke: s.color }, root);

    this.cursor = svg("line", { y1: MARGIN.top, y2: bottom, class: "cursor" }, root);
    this.crosshair = svg("line", { y1: MARGIN.top, y2: bottom, class: "crosshair", visibility: "hidden" }, root);
    this.box.replaceChildren(root, this.tooltip);
    this.setTime(this.time || 0);
  }

  path(steps, up) {
    let d = `M${this.x(0)},${this.y(0) - up}`;
    for (const [t, v] of steps) d += `H${this.x(t).toFixed(1)}V${(this.y(v) - up).toFixed(1)}`;
    return d + `H${this.x(this.until)}`;
  }

  hover(event) {
    if (!this.series) return;
    const box = this.box.getBoundingClientRect();
    const plot = box.width - MARGIN.left - MARGIN.right;
    const time = Math.min(1, Math.max(0, (event.clientX - box.left - MARGIN.left) / plot)) * this.until;
    this.moveLine(this.crosshair, time);
    this.crosshair.setAttribute("visibility", "visible");
    const rows = this.series.map((s) => ({ ...s, value: valueAt(s.steps, time) })).sort((a, b) => b.value - a.value);
    this.tooltip.replaceChildren(el("div", { className: "muted" }, clock(time)), ...rows.map((s) =>
      el("div", {}, el("span", { className: "line-key", style: `background:${s.color}` }), el("b", {}, String(s.value)), ` ${s.name}`)));
    this.tooltip.hidden = false;
    const x = this.x(time);
    const left = x > box.width / 2 ? x - this.tooltip.offsetWidth - 10 : x + 10;
    this.tooltip.style.left = `${Math.max(0, left)}px`;
  }

  unhover() {
    this.tooltip.hidden = true;
    this.crosshair?.setAttribute("visibility", "hidden");
  }
}
