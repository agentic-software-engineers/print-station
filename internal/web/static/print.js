// Starting a print: the button below a file, and the question whether the bed is empty.

import { loadPicture, noPicture } from "./camera.js";
import { $, ask, attempt, during, say, show, wait } from "./core.js";
import { chosenSlots, offerSlots, slotsReady } from "./slots.js";

let printers = [];
let job = null;
// wanted is the printer whose page is open.
let wanted = "";
// sending says whether a file is on its way to a printer.
let sending = false;
// copying says whether a file is on its way that is not printed yet.
let copying = false;
// round counts the questions, so a late picture does not show the bed of another printer.
let round = 0;
// question is the print that is asked about, once its filaments are known.
let question = null;

const chosen = () => printers.find(({ id }) => id === $("#print-on select").value);

// usePrinters takes the printers with their latest status.
export function usePrinters(list) {
  printers = list;
  const select = $("#print-on select");
  const shown = JSON.stringify(list.map(({ id, name }) => [id, name]));
  // The choice is made anew only when the printers changed, so it stays the way it was set.
  if (select.dataset.shown !== shown) {
    const before = select.value || wanted;
    select.dataset.shown = shown;
    select.replaceChildren(...list.map(({ id, name }) => new Option(name, id, false, id === before)));
  }
  $("#print-on").hidden = list.length < 2;
  drawRolls();
  drawPrint();
}

// preferPrinter chooses the printer to print on, until someone chooses another.
export function preferPrinter(id) {
  wanted = id;
  $("#print-on select").value = id;
  drawPrint();
}

// offerPrint sets the plate that the button prints.
export function offerPrint(file, plate) {
  if (job?.file.id !== file.id) $("#sent").hidden = true;
  job = { file, plate };
  drawPrint();
}

function drawPrint() {
  const state = chosen()?.status.state;
  const heater = chosen()?.waitsFor;
  const free = ["idle", "finished", "failed"].includes(state);
  $("#print").disabled = !free || Boolean(heater) || copying;
  $("#send").disabled = !free || copying;
  $("#print-not").hidden = free && !heater;
  if (free && heater) $("#print-not").textContent = say("print.heating", { printer: heater });
  else $("#print-not").textContent = say(["offline", "unknown", undefined].includes(state) ? "print.off" : "print.busy");
}

// drawRolls offers the slots of the printer that is asked about. Other rolls in it start the choice over.
function drawRolls() {
  if (!question || sending) return;
  const slots = printers.find(({ id }) => id === question.printer.id)?.status.slots ?? [];
  const shown = JSON.stringify(slots);
  if (question.shown === shown) return;
  question.shown = shown;
  offerSlots(question.filaments, slots, () => { $("#sure-yes").disabled = sending || !slotsReady(); });
}

$("#print-on select").addEventListener("change", () => {
  $("#sent").hidden = true;
  drawPrint();
});

// The file goes to the printer and waits there. Nothing moves, so nobody has to look at the bed.
$("#send").addEventListener("click", async () => {
  const printer = chosen();
  const { file } = job;
  copying = true;
  $("#sent").hidden = true;
  drawPrint();
  await attempt($("#look .error"), () => during($("#send"), say("print.wait"), async () => {
    await ask("POST", `api/printers/${encodeURIComponent(printer.id)}/send`, { file: file.id });
    // Someone may look at another file by now.
    if (job.file.id !== file.id || chosen()?.id !== printer.id) return;
    $("#sent").textContent = say("send.done", { printer: printer.name });
    $("#sent").hidden = false;
  }));
  copying = false;
  drawPrint();
});

$("#print").addEventListener("click", async () => {
  const printer = chosen();
  // Another file may be opened while the question is there. The one it names is printed.
  const asked = job;
  const mine = ++round;
  const wanted = () => mine === round && dialog.open;
  const dialog = $("#sure");
  const figure = $("figure", dialog);
  // The picture of another printer must not be left over.
  noPicture(figure, say("camera.wait"));
  $("#sure-text").textContent = say("print.sure.text", { printer: printer.name, file: asked.file.name });
  $("#sure-yes").onclick = () => start(printer, asked);
  show($(".error[role=alert]", dialog));
  question = null;
  offerSlots([]);
  $("#sure-yes").disabled = true;
  dialog.showModal();
  $("#sure-no").focus();
  attempt($(".error[role=alert]", dialog), async () => {
    const { filaments } = await ask("GET", `api/files/${asked.file.id}/plates/${asked.plate.number}/filaments`);
    if (!wanted()) return;
    question = { printer, filaments };
    drawRolls();
  });
  while (wanted()) {
    await loadPicture(figure, printer.id, wanted);
    await wait(1);
  }
});

function busy(on) {
  sending = on;
  $("#sure-yes").disabled = on || !slotsReady();
  $("#sure-no").hidden = on;
}

async function start(printer, { file, plate }) {
  busy(true);
  await attempt($("#sure .error[role=alert]"), () => during($("#sure-yes"), say("print.wait"), async () => {
    await ask("POST", `api/printers/${encodeURIComponent(printer.id)}/print`, { file: file.id, plate: plate.number, slots: chosenSlots() });
    $("#sure").close();
    $("#look").close();
    location.hash = printer.id;
    scrollTo({ top: 0, behavior: "smooth" });
  }));
  busy(false);
}

$("#sure-no").addEventListener("click", () => $("#sure").close());
$("#sure").addEventListener("close", () => { question = null; });
// A file on its way cannot be called back, so the question stays until it is there.
$("#sure").addEventListener("cancel", (event) => {
  if (sending) event.preventDefault();
});
