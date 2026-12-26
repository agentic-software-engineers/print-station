// Starting a print: the button below a file, and the question whether the bed is empty.

import { loadPicture } from "./camera.js";
import { $, ask, attempt, say, show, wait } from "./core.js";

let printers = [];
let job = null;
// wanted is the printer whose page is open.
let wanted = "";
// sending says whether a file is on its way to a printer.
let sending = false;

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
  job = { file, plate };
  drawPrint();
}

function drawPrint() {
  const state = chosen()?.status.state;
  const free = ["idle", "finished", "failed"].includes(state);
  $("#print").disabled = !free;
  $("#print-not").hidden = free;
  $("#print-not").textContent = say(["offline", "unknown", undefined].includes(state) ? "print.off" : "print.busy");
}

$("#print-on select").addEventListener("change", drawPrint);

$("#print").addEventListener("click", async () => {
  const printer = chosen();
  const dialog = $("#sure");
  const figure = $("figure", dialog);
  // The picture of another printer must not be left over.
  $("img", figure).hidden = true;
  $("figcaption", figure).hidden = false;
  $("figcaption", figure).textContent = say("camera.wait");
  $("#sure-text").textContent = say("print.sure.text", { printer: printer.name, file: job.file.name });
  $("#sure-yes").onclick = () => start(printer, job);
  show($(".error", dialog));
  dialog.showModal();
  $("#sure-no").focus();
  while (dialog.open) {
    await loadPicture(figure, printer.id);
    await wait(1);
  }
});

function busy(on) {
  sending = on;
  $("#sure-yes").disabled = on;
  $("#sure-no").hidden = on;
  $("#sure-yes").setAttribute("aria-busy", String(on));
  $("#sure-yes").textContent = say(on ? "print.wait" : "print.yes");
}

async function start(printer, { file, plate }) {
  busy(true);
  await attempt($("#sure .error"), async () => {
    await ask("POST", `api/printers/${encodeURIComponent(printer.id)}/print`, { file: file.id, plate: plate.number });
    $("#sure").close();
    $("#look").close();
    location.hash = printer.id;
    scrollTo({ top: 0, behavior: "smooth" });
  });
  busy(false);
}

$("#sure-no").addEventListener("click", () => $("#sure").close());
// A file on its way cannot be called back, so the question stays until it is there.
$("#sure").addEventListener("cancel", (event) => {
  if (sending) event.preventDefault();
});
