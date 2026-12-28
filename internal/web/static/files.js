// The files that can be printed: the list, bringing in new ones, and the look at one of them.

import { $, ask, askTwice, attempt, during, press, say, show } from "./core.js";
import { offerPrint } from "./print.js";

let files = [];
let opened = null;
// closing ends the view in 3D that is open.
let closing = new AbortController();

const plateAt = (file, plate) => `api/files/${file.id}/plates/${plate.number}`;

function duration(seconds) {
  const minutes = Math.max(1, Math.round(seconds / 60));
  if (minutes < 60) return say("files.minutes", { minutes });
  return say("files.hours", { hours: Math.floor(minutes / 60), minutes: minutes % 60 });
}

export async function loadFiles() {
  const found = (await ask("GET", "api/files")).files;
  // The list is drawn again only when something changed, so nothing flickers.
  if (JSON.stringify(found) === JSON.stringify(files)) return;
  files = found;
  drawFiles();
}

// FEW is how many files are found at a glance, without a search.
const FEW = 6;

export function drawFiles() {
  const search = $("#search");
  search.hidden = files.length <= FEW;
  if (search.hidden) search.value = "";
  const wanted = search.value.trim().toLowerCase();
  const found = files.filter(({ name }) => name.toLowerCase().includes(wanted));
  $("#files-none").textContent = files.length && !found.length ? say("files.nothing") : "";
  $("#file-list").replaceChildren(...found.map((file) => {
    const card = $("#file").content.cloneNode(true).firstElementChild;
    const image = $("img", card);
    image.src = `${plateAt(file, file.plates[0])}/picture`;
    image.onerror = () => { image.src = "mark.svg"; };
    $(".title", card).textContent = file.name;
    card.title = file.name;
    const seconds = file.plates.reduce((sum, plate) => sum + (plate.seconds ?? 0), 0);
    $("small", card).textContent = seconds ? duration(seconds) : "";
    card.addEventListener("click", () => openFile(file));
    return card;
  }));
  if (opened) drawOpened();
}

$("#search").addEventListener("input", drawFiles);

// Bringing in files

// stay lets the browser ask before the page closes, since the files come from this device.
const stay = (event) => event.preventDefault();

async function bring(chosen) {
  const label = $("#bring span");
  const input = $("#bring input");
  input.disabled = true;
  addEventListener("beforeunload", stay);
  const place = $("#files-error");
  let last;
  show(place);
  await during(label, say("files.wait"), async () => {
    for (const file of chosen) {
      try {
        if (file.size > 200 * 1024 * 1024) throw new Error("file_too_large");
        last = await ask("POST", `api/files?name=${encodeURIComponent(file.name)}`, file);
      } catch (problem) {
        // The others may still be fine, so the first problem stays to be read, with the file it is about.
        if (!place.hidden) continue;
        show(place, problem);
        if (chosen.length > 1) place.prepend(`${file.name}: `);
      }
    }
  });
  removeEventListener("beforeunload", stay);
  input.disabled = false;
  input.value = "";
  if (!last) return;
  // A new file shows up, whatever someone searched for before.
  $("#search").value = "";
  drawFiles();
  await loadFiles().catch((problem) => show(place, problem));
  // Someone who has something open by now is not interrupted.
  if (chosen.length === 1 && !$("dialog[open]")) openFile(last);
}

$("#bring input").addEventListener("change", (event) => bring([...event.target.files]));

const carriesFiles = (event) => event.dataTransfer?.types.includes("Files") && !$("#files").hidden;
addEventListener("dragover", (event) => {
  event.preventDefault();
  $("#files").classList.toggle("target", carriesFiles(event));
});
addEventListener("dragleave", (event) => {
  if (!event.relatedTarget) $("#files").classList.remove("target");
});
addEventListener("drop", (event) => {
  event.preventDefault();
  $("#files").classList.remove("target");
  if (carriesFiles(event)) bring([...event.dataTransfer.files]);
});

// The look at one file

export function openFile(file) {
  opened = { file, plate: file.plates[0] };
  show($("#look .error"));
  drawOpened();
  $("#look").showModal();
  view();
}

function drawOpened() {
  const { file, plate } = opened;
  offerPrint(file, plate);
  $("#look h2").textContent = file.name;
  const facts = [];
  if (plate.seconds) facts.push(say("files.takes", { duration: duration(plate.seconds) }));
  if (plate.grams) facts.push(say("files.grams", { grams: Math.max(1, Math.round(plate.grams)) }));
  if (opened.size) {
    const cm = (millimetres) => (millimetres / 10).toLocaleString(document.documentElement.lang, { maximumFractionDigits: 1 });
    facts.push(say("files.size", { width: cm(opened.size.x), depth: cm(opened.size.y), height: cm(opened.size.z) }));
  }
  $("#facts").textContent = facts.join(" · ");
  drawLegend();
  const plates = $("#plates");
  plates.hidden = file.plates.length < 2;
  plates.replaceChildren(...file.plates.map((one) => {
    const button = document.createElement("button");
    button.textContent = say("files.plate", { number: one.number });
    press(button, one === plate);
    button.addEventListener("click", () => {
      opened.plate = one;
      drawOpened();
      view();
    });
    return button;
  }));
  const remove = $("#remove-file");
  remove.textContent = say("files.remove");
  askTwice(remove, say("files.remove.sure"), () => attempt($("#look .error"), async () => {
    await ask("DELETE", `api/files/${file.id}`);
    $("#look").close();
    await loadFiles();
  }));
}

// drawLegend names the colours: the filaments of the file, and what comes off after the print.
function drawLegend() {
  const { filaments = [], removed, removedColour } = opened;
  const entries = filaments.filter(({ colour }) => colour).map(({ colour, type }) => [colour, type || colour]);
  if (removed) entries.push([removedColour, say("files.removed")]);
  $("#legend").replaceChildren(...entries.map(([colour, name]) => {
    const entry = document.createElement("li");
    const dot = document.createElement("i");
    dot.style.backgroundColor = colour;
    entry.append(dot, name);
    return entry;
  }));
}

const pressed = (button) => button.getAttribute("aria-pressed") === "true";

// fill lets the view take the whole screen. The page does it itself, since phones do not offer it to a part of a page.
function fill(on) {
  $("#look").classList.toggle("full", on);
  press($("#full"), on);
}

async function view() {
  closing.abort();
  closing = new AbortController();
  const { signal } = closing;
  const place = $("#view");
  const layers = $("#layers");
  const hint = document.createElement("p");
  hint.textContent = say("files.view.wait");
  hint.setAttribute("aria-busy", "true");
  place.replaceChildren(hint);
  layers.hidden = true;
  $("#extras").hidden = true;
  $("#full").hidden = true;
  press($("#play"), false);
  press($("#coin"), false);
  Object.assign(opened, { size: null, filaments: [], removed: false });
  drawOpened();
  try {
    const { openPreview, REMOVED_COLOUR } = await import("./preview.js");
    const preview = await openPreview(place, `${plateAt(opened.file, opened.plate)}/gcode`, signal);
    if (signal.aborted) return;
    const slider = $("input", layers);
    slider.max = preview.layers;
    slider.value = preview.layers;
    const play = $("#play");
    slider.oninput = () => {
      press(play, false);
      preview.showLayers(Number(slider.value));
    };
    play.onclick = () => {
      press(play, !pressed(play));
      if (!pressed(play)) {
        preview.pause();
        return;
      }
      preview.play((layer, on) => {
        slider.value = layer;
        press(play, on);
      });
    };
    const coin = $("#coin");
    coin.onclick = () => {
      press(coin, !pressed(coin));
      preview.showCoin(pressed(coin));
    };
    // The buttons outlive the view, and would keep all of its lines.
    signal.addEventListener("abort", () => { slider.oninput = play.onclick = coin.onclick = null; }, { once: true });
    layers.hidden = preview.layers < 2;
    $("#extras").hidden = false;
    $("#full").hidden = false;
    Object.assign(opened, { size: preview.size, filaments: preview.filaments, removed: preview.removed, removedColour: REMOVED_COLOUR });
    drawOpened();
  } catch {
    if (signal.aborted) return;
    // Without the view in 3D the picture of the slicer has to do.
    const image = new Image();
    image.alt = opened.file.name;
    image.onerror = () => {
      hint.removeAttribute("aria-busy");
      hint.textContent = say("files.view.none");
      place.replaceChildren(hint);
    };
    image.src = `${plateAt(opened.file, opened.plate)}/picture`;
    place.replaceChildren(image);
  }
}

$("#full").addEventListener("click", () => fill(!pressed($("#full"))));
$("#look").addEventListener("cancel", (event) => {
  // Escape leaves the whole screen first.
  if (!pressed($("#full"))) return;
  event.preventDefault();
  fill(false);
});
$("#close-look").addEventListener("click", () => $("#look").close());
$("#look").addEventListener("close", () => {
  closing.abort();
  fill(false);
  opened = null;
});
