// The slots of a printer that changes rolls by itself, and which filament of a file comes from which.

import { $, say } from "./core.js";

// OUTSIDE stands for the roll beside the printer, which is in no slot.
const OUTSIDE = "outside";

const list = $("#rolls");
const warning = $("#rolls-warning");

let filaments = [];
let slots = [];
let changed = () => {};

export const slotName = ({ unit, place }) => (unit ? say("slots.unit", { unit, place }) : say("slots.place", { place }));

// dot is the color of a filament, or a dashed circle for an unknown one.
export function dot(color) {
  const mark = document.createElement("i");
  if (color) mark.style.backgroundColor = color;
  else mark.className = "unknown";
  return mark;
}

const contents = (slot) => (slot.empty ? say("slots.empty") : slot.type || say("slots.unknown"));

// drawSlots shows what is in the slots on the page of a printer.
export function drawSlots(place, held = []) {
  place.hidden = held.length === 0;
  const shown = JSON.stringify([document.documentElement.lang, held]);
  if (place.dataset.shown === shown) return;
  place.dataset.shown = shown;
  $("ul", place).replaceChildren(...held.map((slot) => {
    const row = document.createElement("li");
    row.append(dot(slot.color), `${slotName(slot)}: ${contents(slot)}`);
    return row;
  }));
}

const sameType = (a, b) => a.toUpperCase() === b.toUpperCase();

function distance(a, b) {
  const parts = (color) => [1, 3, 5].map((at) => parseInt(color.slice(at, at + 2), 16));
  const [x, y] = [parts(a), parts(b)];
  return Math.hypot(...x.map((part, i) => part - y[i]));
}

// suggest pairs filaments with slots: the material must be the same, and then the closest colors go first. Each slot is
// suggested once.
function suggest() {
  const pairs = filaments.flatMap((filament) => slots
    .filter((slot) => !slot.empty && slot.type && filament.type && slot.color && filament.color && sameType(slot.type, filament.type))
    .map((slot) => ({ filament, slot, far: distance(slot.color, filament.color) })));
  pairs.sort((a, b) => a.far - b.far);
  const chosen = new Map();
  const taken = new Set();
  for (const { filament, slot } of pairs) {
    if (chosen.has(filament.id) || taken.has(slot.id)) continue;
    chosen.set(filament.id, slot.id);
    taken.add(slot.id);
  }
  return chosen;
}

const chosenIn = (select) => slots.find(({ id }) => String(id) === select.value);

function check() {
  const lines = [];
  if (filaments.length > 1 && !slots.some(({ empty }) => !empty)) lines.push(say("slots.none"));
  for (const [at, select] of [...list.querySelectorAll("select")].entries()) {
    const slot = chosenIn(select);
    select.previousElementSibling.replaceWith(dot(slot?.color));
    if (!slot) continue;
    const { type } = filaments[at];
    if (!slot.type) lines.push(say("slots.check", { slot: slotName(slot) }));
    else if (type && !sameType(slot.type, type)) lines.push(say("slots.wrong", { slot: slotName(slot), held: slot.type, wanted: type }));
  }
  warning.hidden = lines.length === 0;
  warning.textContent = [...new Set(lines)].join(" ");
  changed();
}

// offerSlots shows a choice for every filament. Nothing is to choose when there is one filament and no slot.
export function offerSlots(wanted, held = [], onChange = () => {}) {
  [filaments, slots, changed] = [wanted, held, onChange];
  const none = filaments.length === 0 || (filaments.length === 1 && slots.length === 0);
  const chosen = suggest();
  list.replaceChildren(...(none ? [] : filaments).map((filament) => {
    const row = document.createElement("li");
    const label = document.createElement("span");
    label.className = "wanted";
    const name = filaments.length > 1 ? say("slots.color", { number: filament.id }) : say("slots.filament");
    label.append(dot(filament.color), [name, filament.type].filter(Boolean).join(" · "));
    const select = document.createElement("select");
    select.setAttribute("aria-label", name);
    if (filaments.length === 1) select.append(new Option(say("slots.outside"), OUTSIDE));
    else select.append(new Option(say("slots.choose"), ""));
    for (const slot of slots) {
      const option = new Option(`${slotName(slot)} · ${contents(slot)}`, slot.id);
      option.disabled = Boolean(slot.empty);
      select.append(option);
    }
    if (chosen.has(filament.id)) select.value = chosen.get(filament.id);
    select.addEventListener("change", check);
    row.append(label, "→", dot(), select);
    return row;
  }));
  $("#rolls-box").hidden = none;
  check();
}

// slotsReady says whether every filament has its roll.
export const slotsReady = () => [...list.querySelectorAll("select")].every((select) => select.value);

// chosenSlots is the slot for each filament, by its number, and empty for the roll outside.
export function chosenSlots() {
  const selects = [...list.querySelectorAll("select")];
  return Object.fromEntries(selects.flatMap((select, at) => {
    const slot = chosenIn(select);
    return slot ? [[filaments[at].id, slot.id]] : [];
  }));
}
