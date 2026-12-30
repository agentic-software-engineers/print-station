// Leaving a failed piece out of a print: the plate from above, on which one is chosen.

import { $, ask, askTwice, attempt, during, say, show, wait } from "./core.js";

const dialog = $("#skip");
const canvas = $("canvas", dialog);
const go = $("#skip-go");
// REACH is how far beside a piece a finger may land, in parts of the width of the plate.
const REACH = 0.05;

let printer = "";
let plan = null;
// points holds the number of the piece at every point of the picture, or 0.
let points = null;
let chosen = 0;
// sending says whether the printer is being told.
let sending = false;
// round counts the openings, so a late answer does not show the plate of another print.
let round = 0;

// nameOf is the number people see. The one of the slicer can be long.
const nameOf = (id) => plan.pieces.indexOf(id) + 1;

export async function openSkip(id) {
  const mine = ++round;
  printer = id;
  plan = points = null;
  chosen = 0;
  show($(".error", dialog));
  $("#plate").hidden = true;
  $("#marks").replaceChildren();
  drawChoice();
  dialog.showModal();
  $("#skip-wait").hidden = false;
  let answer;
  let problem;
  try {
    answer = await ask("GET", `api/printers/${encodeURIComponent(id)}/pieces`);
  } catch (caught) {
    problem = caught;
  }
  if (mine !== round) return;
  $("#skip-wait").hidden = true;
  show($(".error", dialog), problem);
  if (answer) take(answer);
}

function take(answer) {
  plan = answer;
  points = new Int32Array(plan.width * plan.height);
  for (let i = 0, at = 0; i < plan.runs.length; i += 2) {
    points.fill(plan.runs[i], at, at + plan.runs[i + 1]);
    at += plan.runs[i + 1];
  }
  $("#plate").hidden = false;
  drawMarks();
  drawPlate();
}

const isSkipped = (id) => plan.skipped.includes(id);

// drawMarks puts a button with its number on the middle of every piece.
function drawMarks() {
  const boxes = new Map(plan.pieces.map((id) => [id, [Infinity, Infinity, -1, -1]]));
  points.forEach((id, at) => {
    if (!id) return;
    const box = boxes.get(id);
    const x = at % plan.width;
    const y = Math.floor(at / plan.width);
    box[0] = Math.min(box[0], x);
    box[1] = Math.min(box[1], y);
    box[2] = Math.max(box[2], x);
    box[3] = Math.max(box[3], y);
  });
  $("#marks").replaceChildren(...plan.pieces.map((id) => {
    const [left, top, right, bottom] = boxes.get(id);
    const mark = document.createElement("button");
    mark.type = "button";
    mark.dataset.id = id;
    mark.textContent = nameOf(id);
    mark.style.left = `${((left + right + 1) / 2 / plan.width) * 100}%`;
    mark.style.top = `${((top + bottom + 1) / 2 / plan.height) * 100}%`;
    mark.addEventListener("click", () => choose(id));
    return mark;
  }));
}

function drawPlate() {
  canvas.width = plan.width;
  canvas.height = plan.height;
  const paint = canvas.getContext("2d");
  // The colours come from the styles, so they fit the look.
  const colour = (name) => getComputedStyle($(`.${name}`, dialog)).color;
  const colours = { usual: colour("usual"), chosen: colour("chosen"), skipped: colour("skipped") };
  paint.clearRect(0, 0, plan.width, plan.height);
  for (let i = 0, at = 0; i < plan.runs.length; i += 2) {
    const [id, count] = [plan.runs[i], plan.runs[i + 1]];
    if (id) {
      paint.fillStyle = colours[isSkipped(id) ? "skipped" : id === chosen ? "chosen" : "usual"];
      // A run may go on in the next row.
      for (let from = at; from < at + count;) {
        const x = from % plan.width;
        const long = Math.min(plan.width - x, at + count - from);
        paint.fillRect(x, Math.floor(from / plan.width), long, 1);
        from += long;
      }
    }
    at += count;
  }
  for (const mark of $("#marks").children) {
    const id = Number(mark.dataset.id);
    mark.disabled = isSkipped(id) || sending;
    mark.setAttribute("aria-pressed", String(id === chosen));
    mark.setAttribute("aria-label", say(isSkipped(id) ? "skip.piece.gone" : "skip.piece", { number: nameOf(id) }));
  }
}

function drawChoice() {
  go.disabled = !chosen || sending;
  go.textContent = chosen ? say("skip.go", { number: nameOf(chosen) }) : say("skip.none");
  // A new choice starts the question over.
  askTwice(go, say("skip.sure"), skip);
}

function choose(id) {
  if (sending || isSkipped(id)) return;
  chosen = id;
  show($(".error", dialog));
  drawPlate();
  drawChoice();
}

// nearest is the piece at a point of the picture, or the closest one within reach.
function nearest(x, y) {
  const reach = Math.round(plan.width * REACH);
  let best = 0;
  let least = reach * reach + 1;
  for (let row = Math.max(0, y - reach); row <= Math.min(plan.height - 1, y + reach); row++) {
    for (let column = Math.max(0, x - reach); column <= Math.min(plan.width - 1, x + reach); column++) {
      const id = points[row * plan.width + column];
      const far = (column - x) ** 2 + (row - y) ** 2;
      if (id && far < least) [best, least] = [id, far];
    }
  }
  return best;
}

canvas.addEventListener("click", (event) => {
  const box = canvas.getBoundingClientRect();
  const at = (now, from, size, count) => Math.min(count - 1, Math.max(0, Math.floor(((now - from) / size) * count)));
  const id = nearest(at(event.clientX, box.left, box.width, plan.width), at(event.clientY, box.top, box.height, plan.height));
  if (id) choose(id);
});

async function skip() {
  const piece = chosen;
  const path = `api/printers/${encodeURIComponent(printer)}`;
  sending = true;
  go.disabled = true;
  drawPlate();
  await attempt($(".error", dialog), () => during(go, say("print.moment"), async () => {
    await ask("POST", `${path}/skip`, { piece });
    // Only the reports of the printer show that it really does so.
    for (let tries = 0; tries < 15; tries++) {
      plan.skipped = (await ask("GET", `${path}/pieces`)).skipped;
      if (isSkipped(piece)) {
        chosen = 0;
        return;
      }
      await wait(1);
    }
    throw new Error("piece_unconfirmed");
  }));
  sending = false;
  drawPlate();
  drawChoice();
}

$("#close-skip").addEventListener("click", () => {
  if (!sending) dialog.close();
});
// The question stays until the printer has answered.
dialog.addEventListener("cancel", (event) => {
  if (sending) event.preventDefault();
});
