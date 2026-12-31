// The prints of all printers that were started here.

import { $, ask, say, show } from "./core.js";
import { dot } from "./slots.js";

const dialog = $("#prints");
const list = $("ul", dialog);
const hint = $(".hint", dialog);
const place = $(".error", dialog);

// round counts the openings, so a late answer does not end up in a newer list.
let round = 0;

export async function openPrints() {
  const mine = ++round;
  list.replaceChildren();
  hint.textContent = say("stored.wait");
  show(place);
  dialog.showModal();
  let prints = [];
  let problem;
  try {
    ({ prints } = await ask("GET", "api/prints"));
  } catch (caught) {
    problem = caught;
  }
  if (mine !== round || !dialog.open) return;
  show(place, problem);
  list.replaceChildren(...prints.map(row));
  hint.textContent = prints.length || problem ? "" : say("prints.none");
}

function row({ file, printer, date, filaments }) {
  const item = document.createElement("li");
  const name = document.createElement("strong");
  name.textContent = file;
  const when = document.createElement("small");
  when.textContent = `${printer} · ${new Date(date).toLocaleString(document.documentElement.lang, { dateStyle: "medium", timeStyle: "short" })}`;
  item.append(name, when, ...filaments.map(({ type, color, grams }) => {
    const line = document.createElement("span");
    const weight = grams && say("prints.grams", { grams: grams.toLocaleString(document.documentElement.lang, { maximumFractionDigits: 1 }) });
    line.append(dot(color), [type || say("slots.filament"), weight].filter(Boolean).join(" · "));
    return line;
  }));
  return item;
}

$("#close-prints").addEventListener("click", () => dialog.close());
