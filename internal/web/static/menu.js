// The menu at the top: the files, the printers and the settings.

import { $, say } from "./core.js";

const place = $("#to-printers");
const button = $("button", place);
const list = $("#printer-menu");

const open = (on) => {
  button.setAttribute("aria-expanded", String(on));
  place.classList.toggle("open", on);
};

export const closeMenu = () => open(false);

const mark = (link, on) => {
  if (on) link.setAttribute("aria-current", "page");
  else link.removeAttribute("aria-current");
};

// drawMenu shows where the page is. A single printer needs no choice, so its entry leads straight to it.
export function drawMenu(visible, printers, { atFiles, current }) {
  const files = $("#to-files");
  const single = $("a", place);
  files.hidden = place.hidden = !visible;
  mark(files, atFiles);
  single.hidden = printers.length > 1;
  button.hidden = !single.hidden;
  mark(single, !atFiles);
  mark(button, !atFiles);
  if (!visible || button.hidden) closeMenu();
  const entries = [{ id: "", name: say("menu.overview") }, ...printers];
  // The list is made anew only when something in it changed, so it keeps the focus.
  const shown = JSON.stringify([atFiles, current, entries]);
  if (list.dataset.shown === shown) return;
  list.dataset.shown = shown;
  list.replaceChildren(...entries.map(({ id, name, mark: colour }) => {
    const item = document.createElement("li");
    const link = document.createElement("a");
    link.href = `#${id}`;
    link.textContent = name;
    if (colour) link.dataset.mark = colour;
    mark(link, !atFiles && id === current);
    // The page may be the one that is open already.
    link.addEventListener("click", closeMenu);
    item.append(link);
    return item;
  }));
}

button.addEventListener("click", () => open(!place.classList.contains("open")));
addEventListener("click", (event) => {
  if (!place.contains(event.target)) closeMenu();
});
place.addEventListener("focusout", (event) => {
  if (event.relatedTarget && !place.contains(event.relatedTarget)) closeMenu();
});
place.addEventListener("keydown", (event) => {
  if (event.key !== "Escape" || !place.classList.contains("open")) return;
  closeMenu();
  button.focus();
});
