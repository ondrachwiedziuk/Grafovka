// Labels with QR or Aztec codes for the S1 Bluetooth label printers: 384 dots (48 mm) wide, black and
// white, on continuous paper. The look and the commands are the same as in
// generate_QR.py and print_label.py, which were used with swordmap.

import { aztec } from "./aztec.js";

const WIDTH = 384;
const MARGIN = 8;
const PADDING = 16; // above and below
const GAP = 14; // between the name, the picture of the code and the code
const LINE_GAP = 4;
const FONT_SIZE = 60;
// Metrics of DejaVu Sans, relative to the font size.
const ASCENT = 56 / 60;
const LINE_HEIGHT = 57 / 60;

let fonts;
function loadFonts() {
  fonts ??= Promise.all([["", "400"], ["-Bold", "700"]].map(async ([suffix, weight]) => {
    const font = new FontFace("Label", `url(/static/vendor/DejaVuSans${suffix}.woff)`, { weight });
    document.fonts.add(await font.load());
  }));
  return fonts;
}

const font = (weight, size) => `${weight} ${size}px Label`;

function textWidth(context, text) {
  const m = context.measureText(text);
  return Math.ceil(m.actualBoundingBoxRight) + Math.ceil(m.actualBoundingBoxLeft);
}

function wrap(context, text, width) {
  const lines = [];
  for (const word of text.split(" ")) {
    const longer = lines.length ? `${lines.at(-1)} ${word}` : word;
    if (lines.length && textWidth(context, longer) <= width) lines[lines.length - 1] = longer;
    else lines.push(word);
  }
  return lines;
}

function qr(text) {
  const code = qrcode(0, "H");
  code.addData(text);
  code.make();
  const count = code.getModuleCount();
  return Array.from({ length: count }, (_, row) => Array.from({ length: count }, (_, column) => code.isDark(row, column)));
}

// drawLabel paints the label to the canvas: the name, the address as a QR or Aztec code, and
// the code to type.
export async function drawLabel(canvas, name, code, url, type = "qr") {
  await loadFonts();
  const inner = WIDTH - 2 * MARGIN;
  let context = canvas.getContext("2d", { willReadFrequently: true });

  // A long word would not fit, so the font gets smaller.
  let size = FONT_SIZE;
  context.font = font(700, size);
  while (size > 16 && name.split(" ").some((word) => textWidth(context, word) > inner)) {
    size -= 2;
    context.font = font(700, size);
  }
  const lines = wrap(context, name, inner);
  const lineHeight = Math.round(size * LINE_HEIGHT);
  const nameHeight = lines.length * (lineHeight + LINE_GAP) - LINE_GAP;

  canvas.width = WIDTH;
  canvas.height = PADDING + nameHeight + GAP + inner + GAP + Math.round(FONT_SIZE * ASCENT) + PADDING;
  context = canvas.getContext("2d", { willReadFrequently: true });
  context.fillStyle = "#fff";
  context.fillRect(0, 0, canvas.width, canvas.height);
  context.fillStyle = "#000";

  const write = (text, weight, fontSize, top) => {
    context.font = font(weight, fontSize);
    context.fillText(text, Math.floor((WIDTH - textWidth(context, text)) / 2), top + Math.round(fontSize * ASCENT));
  };
  let y = PADDING;
  for (const line of lines) {
    write(line, 700, size, y);
    y += lineHeight + LINE_GAP;
  }
  y += GAP - LINE_GAP;

  const squares = type === "aztec" ? aztec(url) : qr(url);
  const border = type === "aztec" ? 0 : 1; // Aztec does not need any
  const modules = squares.length + 2 * border;
  const module = (dot) => Math.floor(((dot + 0.5) * modules) / inner) - border;
  for (let row = 0; row < inner; row++) {
    for (let column = 0; column < inner; column++) {
      const [r, c] = [module(row), module(column)];
      if (squares[r]?.[c]) {
        context.fillRect(MARGIN + column, y + row, 1, 1);
      }
    }
  }
  y += inner + GAP;
  write(code, 400, FONT_SIZE, y);

  // The printer has no grey, so the smooth edges are cut at one half.
  const image = context.getImageData(0, 0, canvas.width, canvas.height);
  for (let i = 0; i < image.data.length; i += 4) {
    image.data.fill(image.data[i] < 128 ? 0 : 255, i, i + 3);
  }
  context.putImageData(image, 0, 0);
}

const CHUNK_LINES = 32; // the printer takes the picture in blocks of this many lines
const EMPTY_CHUNKS = 5; // white strip at the end (20 mm), as the printer stops before it prints everything
const DENSITY = 12; // 1-15, higher is darker
const SPEED = 3; // 1-5, lower is darker

// printJob returns everything to send to print one label, as [bytes, pause in ms].
export function printJob(canvas) {
  const { width, height } = canvas;
  const { data } = canvas.getContext("2d").getImageData(0, 0, width, height);
  const perLine = Math.ceil(width / 8);
  const lines = (Math.ceil(height / CHUNK_LINES) + EMPTY_CHUNKS) * CHUNK_LINES;
  const raster = new Uint8Array(perLine * lines);
  for (let y = 0; y < height; y++) {
    for (let x = 0; x < width; x++) {
      if (data[4 * (y * width + x)] < 128) raster[y * perLine + (x >> 3)] |= 0x80 >> (x % 8);
    }
  }
  const job = [
    [[0x10, 0xff, 0xf1, 0x03], 100], // enable
    [new Array(12).fill(0), 100], // wake up
    [[0x1f, 0x80, 0x01, 0x10], 50], // continuous paper
    [[0x1b, 0x4e, 0x04, DENSITY], 50],
    [[0x1b, 0x4e, 0x0d, SPEED], 50],
    [[0x1d, 0x76, 0x30, 0x00, perLine & 0xff, perLine >> 8, lines & 0xff, lines >> 8], 10], // picture follows
  ];
  for (let i = 0; i < raster.length; i += perLine * CHUNK_LINES) {
    job.push([raster.subarray(i, i + perLine * CHUNK_LINES), 5]);
  }
  job.push([[0x1b, 0x4a, 0x70], 0]); // feed past the tear bar
  job.push([[0x10, 0xff, 0xf1, 0x45], 0]); // end of job
  return job.map(([bytes, pause]) => [Uint8Array.from(bytes), pause]);
}

const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// Printer talks to a paired printer over Bluetooth, which Web Serial offers as a serial port.
export class Printer {
  static supported = "serial" in navigator;

  // restore finds a printer which was chosen before. It returns whether there is one.
  async restore() {
    const ports = Printer.supported ? await navigator.serial.getPorts() : [];
    this.port = ports.length === 1 ? ports[0] : null;
    return !!this.port;
  }

  async choose() {
    this.port = await navigator.serial.requestPort();
  }

  async print(canvases) {
    if (!this.port) await this.choose();
    await this.port.open({ baudRate: 115200 });
    try {
      const writer = this.port.writable.getWriter();
      try {
        for (const canvas of canvases) {
          for (const [bytes, pause] of printJob(canvas)) {
            await writer.write(bytes);
            if (pause) await sleep(pause);
          }
        }
        await sleep(1000); // closing at once could throw away the end
      } finally {
        writer.releaseLock();
      }
    } finally {
      await this.port.close();
    }
  }
}
