// A worker that reads G-code and gives the lines of plastic in it: where each begins and ends, and how thick it is.

// Every line of plastic takes this many numbers: x, y and z of both ends, its width, its height, and the
// number of its filament, or REMOVED for what comes off after the print.
const PARTS = 9;
const REMOVED = -1;
// Above this count only what can be seen from outside is kept.
const LIMIT = 400_000;
const INSIDE = /infill|inner wall|internal/i;

// Lines collects numbers in an array that grows.
class Lines {
  data = new Float32Array(1 << 18);
  length = 0;
  add(...numbers) {
    if (this.length + numbers.length > this.data.length) {
      const larger = new Float32Array(this.data.length * 2);
      larger.set(this.data);
      this.data = larger;
    }
    this.data.set(numbers, this.length);
    this.length += numbers.length;
  }
  get count() { return this.length / PARTS; }
}

export function read(text, outsideOnly = false) {
  const lines = new Lines();
  // ends[n] is the count of lines up to the top of layer n.
  const ends = [];
  const at = { X: 0, Y: 0, Z: 0, E: 0 };
  let relative = false;
  let relativeE = false;
  let width = 0.42;
  let height = 0.2;
  // Before the first feature the printer only cleans its nozzle.
  let printing = false;
  let removed = false;
  let filament = 0;
  // What the file says about its filaments, by their numbers.
  const about = { colour: [], type: [] };
  let start = 0;

  while (start < text.length) {
    let end = text.indexOf("\n", start);
    if (end < 0) end = text.length;
    const line = text.slice(start, end).trim();
    start = end + 1;

    if (line[0] === ";") {
      const [, name, value] = /^;\s*([A-Z_ ]+?)\s*(?::\s*(.*))?$/.exec(line) ?? [];
      if (name === "FEATURE" || name === "TYPE") {
        printing = !/custom|skirt|prime|flush/i.test(value) && !(outsideOnly && INSIDE.test(value));
        removed = /support|brim|raft/i.test(value);
      }
      else if (name === "LINE_WIDTH" || name === "WIDTH") width = Number(value) || width;
      else if (name === "LAYER_HEIGHT" || name === "HEIGHT") height = Number(value) || height;
      else if (name === "CHANGE_LAYER" || name === "LAYER_CHANGE") {
        if (lines.count > (ends.at(-1) ?? 0)) ends.push(lines.count);
      } else {
        const [, key, list] = /^;\s*filament_(colour|type)\s*=\s*(.*)$/.exec(line) ?? [];
        if (key) about[key] = list.split(";").map((one) => one.trim());
      }
      continue;
    }
    // Numbers this large are no filaments but orders to the machine.
    const chosen = Number(/^T(\d+)/.exec(line)?.[1] ?? NaN);
    if (chosen < 64) filament = chosen;
    const word = /^[GM]\d+/.exec(line)?.[0];
    if (word === "G90") relative = relativeE = false;
    else if (word === "G91") relative = relativeE = true;
    else if (word === "M82") relativeE = false;
    else if (word === "M83") relativeE = true;
    if (!/^G([0-3]|92)$/.test(word ?? "")) continue;

    const said = {};
    for (const [, letter, number] of line.split(";")[0].slice(word.length).matchAll(/([XYZEIJ])\s*(-?\d*\.?\d+)/g)) said[letter] = Number(number);
    if (word === "G92") {
      Object.assign(at, Object.fromEntries(Object.entries(said).filter(([letter]) => letter in at)));
      continue;
    }
    const to = { ...at };
    for (const letter of ["X", "Y", "Z", "E"]) {
      if (letter in said) to[letter] = said[letter] + ((letter === "E" ? relativeE : relative) ? at[letter] : 0);
    }
    const moves = to.X !== at.X || to.Y !== at.Y || word === "G2" || word === "G3";
    if (printing && moves && to.E > at.E) {
      let from = at;
      for (const point of word === "G2" || word === "G3" ? arc(at, to, said, word === "G2") : [to]) {
        lines.add(from.X, from.Y, from.Z, point.X, point.Y, point.Z, width, height, removed ? REMOVED : filament);
        from = point;
      }
    }
    Object.assign(at, to);
  }
  if (lines.count > (ends.at(-1) ?? 0)) ends.push(lines.count);
  const data = lines.data.slice(0, lines.length);
  const used = new Set();
  for (let i = PARTS - 1; i < data.length; i += PARTS) used.add(data[i]);
  const filaments = [...used].filter((number) => number !== REMOVED).sort((a, b) => a - b).map((number) => ({
    number, colour: /^#[0-9a-f]{6}/i.exec(about.colour[number] ?? "")?.[0], type: about.type[number] ?? "",
  }));
  return { lines: data, ends, filaments, removed: used.has(REMOVED) };
}

// arc gives points along a curve around the center that I and J name.
function arc(from, to, { I = 0, J = 0 }, clockwise) {
  const center = { X: from.X + I, Y: from.Y + J };
  const radius = Math.hypot(I, J);
  const begin = Math.atan2(-J, -I);
  let turn = Math.atan2(to.Y - center.Y, to.X - center.X) - begin;
  if (clockwise && turn >= -1e-6) turn -= 2 * Math.PI;
  if (!clockwise && turn <= 1e-6) turn += 2 * Math.PI;
  const steps = Math.min(64, Math.max(1, Math.ceil(Math.abs(turn) * Math.max(radius, 1) / 1.5), Math.ceil(Math.abs(turn) / 0.4)));
  return Array.from({ length: steps }, (_, step) => {
    const part = (step + 1) / steps;
    if (part === 1) return to;
    const angle = begin + turn * part;
    return { X: center.X + radius * Math.cos(angle), Y: center.Y + radius * Math.sin(angle), Z: from.Z + (to.Z - from.Z) * part };
  });
}

self.onmessage = async ({ data: path }) => {
  try {
    const response = await fetch(path);
    if (!response.ok) throw new Error();
    const text = await response.text();
    let model = read(text);
    if (model.lines.length / PARTS > LIMIT) model = read(text, true);
    if (!model.ends.length) throw new Error();
    self.postMessage(model, [model.lines.buffer]);
  } catch {
    self.postMessage(null);
  }
};
