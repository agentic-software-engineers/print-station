// The files that can be printed: the list, bringing in new ones, and the look at one of them.

import { $, ask, askTwice, attempt, say, show } from "./core.js";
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

export function drawFiles() {
  $("#file-list").replaceChildren(...files.map((file) => {
    const card = $("#file").content.cloneNode(true).firstElementChild;
    const image = $("img", card);
    image.src = `${plateAt(file, file.plates[0])}/picture`;
    image.onerror = () => { image.src = "mark.svg"; };
    $(".title", card).textContent = file.name;
    const seconds = file.plates.reduce((sum, plate) => sum + (plate.seconds ?? 0), 0);
    $("small", card).textContent = seconds ? duration(seconds) : "";
    card.addEventListener("click", () => openFile(file));
    return card;
  }));
  if (opened) drawOpened();
}

// Bringing in files

async function bring(chosen) {
  const label = $("#bring span");
  const input = $("#bring input");
  input.disabled = true;
  label.textContent = say("files.wait");
  let last;
  await attempt($("#files-error"), async () => {
    for (const file of chosen) {
      if (file.size > 200 * 1024 * 1024) throw new Error("file_too_large");
      last = await ask("POST", `api/files?name=${encodeURIComponent(file.name)}`, file);
    }
  });
  input.disabled = false;
  input.value = "";
  label.textContent = say("files.add");
  if (!last) return;
  await attempt($("#files-error"), loadFiles);
  if (chosen.length === 1) openFile(last);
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
  $("#facts").textContent = facts.join(" · ");
  const plates = $("#plates");
  plates.hidden = file.plates.length < 2;
  plates.replaceChildren(...file.plates.map((one) => {
    const button = document.createElement("button");
    button.textContent = say("files.plate", { number: one.number });
    button.setAttribute("aria-pressed", String(one === plate));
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

async function view() {
  closing.abort();
  closing = new AbortController();
  const { signal } = closing;
  const place = $("#view");
  const layers = $("#layers");
  const hint = document.createElement("p");
  hint.textContent = say("files.view.wait");
  place.replaceChildren(hint);
  layers.hidden = true;
  try {
    const { openPreview } = await import("./preview.js");
    const preview = await openPreview(place, `${plateAt(opened.file, opened.plate)}/gcode`, signal);
    if (signal.aborted) return;
    const slider = $("input", layers);
    slider.max = preview.layers;
    slider.value = preview.layers;
    slider.oninput = () => preview.showLayers(Number(slider.value));
    layers.hidden = preview.layers < 2;
  } catch {
    if (signal.aborted) return;
    // Without the view in 3D the picture of the slicer has to do.
    const image = new Image();
    image.alt = opened.file.name;
    image.onerror = () => {
      hint.textContent = say("files.view.none");
      place.replaceChildren(hint);
    };
    image.src = `${plateAt(opened.file, opened.plate)}/picture`;
    place.replaceChildren(image);
  }
}

$("#close-look").addEventListener("click", () => $("#look").close());
$("#look").addEventListener("close", () => {
  closing.abort();
  opened = null;
});
