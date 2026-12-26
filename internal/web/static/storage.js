// The files on the storage of a printer: bring one here, save it on this device, or delete it.

import { $, ask, during, say, show, translate } from "./core.js";
import { loadFiles, openFile } from "./files.js";

const dialog = $("#storage");
const list = $("ul", dialog);
const hint = $(".hint", dialog);
const place = $(".error", dialog);

// round counts the openings, so a late answer does not end up in the list of another printer.
let round = 0;

export async function openStorage(id) {
  const mine = ++round;
  const at = `api/printers/${encodeURIComponent(id)}/files`;
  list.replaceChildren();
  list.inert = false;
  hint.textContent = say("stored.wait");
  hint.setAttribute("aria-busy", "true");
  show(place);
  dialog.showModal();
  let files = [];
  let problem;
  try {
    ({ files } = await ask("GET", at));
  } catch (caught) {
    problem = caught;
  }
  if (mine !== round || !dialog.open) return;
  hint.removeAttribute("aria-busy");
  show(place, problem);
  list.replaceChildren(...files.map((file) => row(at, file)));
  hint.textContent = files.length || problem ? "" : say("stored.none");
}

function row(at, { path, name, size }) {
  const item = $("#stored-file").content.cloneNode(true).firstElementChild;
  translate(item);
  const query = `path=${encodeURIComponent(path)}`;
  const note = $("small", item);
  const about = say("stored.size", { size: Math.max(0.1, size / 1e6).toLocaleString(document.documentElement.lang, { maximumFractionDigits: 1 }) });
  $("strong", item).textContent = name;
  note.textContent = about;
  $(".save", item).href = `${at}/content?${query}`;

  // work does something that takes a while, during which no other button works.
  const work = async (text, action) => {
    show(place);
    const mine = round;
    list.inert = true;
    try {
      await during(note, text, action);
    } catch (problem) {
      if (mine === round) show(place, problem);
    }
    if (mine === round) list.inert = false;
  };
  $(".fetch", item).addEventListener("click", () => work(say("files.wait"), async () => {
    const mine = round;
    const file = await ask("POST", at, { path });
    await loadFiles();
    // Someone who closed the list or opened another one is busy with something else by now.
    if (mine !== round || !dialog.open) return;
    dialog.close();
    openFile(file);
  }));

  const sure = (on) => {
    $(".question", item).hidden = !on;
    for (const icon of item.querySelectorAll(".icon")) icon.hidden = on;
  };
  $(".delete", item).addEventListener("click", () => {
    sure(true);
    $(".no", item).focus();
  });
  $(".no", item).addEventListener("click", () => sure(false));
  $(".yes", item).addEventListener("click", () => work(say("stored.deleting"), async () => {
    sure(false);
    await ask("DELETE", `${at}?${query}`);
    item.remove();
    if (!list.children.length) hint.textContent = say("stored.none");
  }));
  return item;
}

$("#close-storage").addEventListener("click", () => dialog.close());
