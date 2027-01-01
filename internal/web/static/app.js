// The page of Print Station: it asks the interface of the server and shows what it says.

import { loadPicture, noPicture } from "./camera.js";
import { $, ask, askTwice, attempt, confirmed, during, onSignedOut, say, show, translate, useTexts, wait } from "./core.js";
import { drawFiles, loadFiles } from "./files.js";
import { preferPrinter, usePrinters } from "./print.js";
import { openPrints } from "./prints.js";
import { openSkip } from "./skip.js";
import { drawSlots } from "./slots.js";
import { openStorage } from "./storage.js";
import { closeMenu, drawMenu } from "./menu.js";
import { drawUpdate, hideUpdate, loadUpdate } from "./update.js";

const settingsError = $("#settings > .error");

let state = { languages: [], makers: [] };
let printers = [];
// adding says whether the form for another printer is open.
let adding = false;
// current is the printer whose page is open, and empty in the overview and beside the files.
let current = "";
// FILES is the address of the page with the files. No ID of a printer has a slash.
const FILES = "/files";
let atFiles = false;

// Languages

function chosenLanguage() {
  const known = state.languages.map((language) => language.code);
  const wanted = [localStorage.getItem("language"), ...navigator.languages.map((code) => code.split("-")[0])];
  return wanted.find((code) => known.includes(code)) ?? "en";
}

async function speak(code) {
  useTexts(await (await fetch(`lang/${code}.json`)).json());
  document.documentElement.lang = code;
  document.title = say("title");
  translate(document);
  translate($("#printer").content);
  drawFiles();
  for (const select of document.querySelectorAll("select.language")) {
    select.replaceChildren(...state.languages.map(({ code: value, name }) => new Option(name, value, false, value === code)));
  }
  $("#makers").replaceChildren(...state.makers.map(({ type, name }) => new Option(name, type)));
  drawMakerHint();
  drawUpdate();
  draw();
  drawList();
  usePrinters(printers);
  if ($("#settings").open) await attempt(settingsError, loadToken);
}

for (const select of document.querySelectorAll("select.language")) {
  select.addEventListener("change", () => {
    localStorage.setItem("language", select.value);
    speak(select.value);
  });
}

// Look

for (const input of document.querySelectorAll("#looks input")) {
  input.checked = input.value === (localStorage.getItem("look") ?? "");
  input.addEventListener("change", () => {
    if (input.value) localStorage.setItem("look", input.value);
    else localStorage.removeItem("look");
    document.documentElement.style.colorScheme = input.value;
  });
}

// Printers

function finishText(finishAt) {
  const at = new Date(finishAt);
  const language = document.documentElement.lang;
  const time = at.toLocaleTimeString(language, { hour: "numeric", minute: "2-digit" });
  const midnight = (date) => new Date(date.getFullYear(), date.getMonth(), date.getDate());
  const days = Math.round((midnight(at) - midnight(new Date())) / 86_400_000);
  if (days <= 0) return say("finish.today", { time });
  if (days === 1) return say("finish.tomorrow", { time });
  return say("finish.later", { time, day: at.toLocaleDateString(language, { weekday: "long", day: "numeric", month: "long" }) });
}

// helpFor leads to what the maker of the printer writes about a problem. Nothing goes there before a person opens it.
function helpFor({ code, help }) {
  const link = document.createElement(help ? "a" : "span");
  link.className = "help";
  link.textContent = help ? say("details.errors.help", { code }) : code;
  if (help) Object.assign(link, { href: help.replace("{language}", document.documentElement.lang), target: "_blank", rel: "noreferrer" });
  return link;
}

// problemText says what is wrong. Several codes often mean the same, and what has words of its own says more than the rest.
function problemText(problems = []) {
  const kinds = new Set(problems.map(({ kind }) => kind));
  if (kinds.size > 1) kinds.delete("other");
  return [...kinds].map((kind) => say(`problem.${kind}`)).join("\n");
}

function details(status) {
  const rows = [];
  if (status.file) rows.push(["details.file", status.file]);
  if (status.plate) rows.push(["details.plate", String(status.plate)]);
  if (status.layer != null && status.layers) rows.push(["details.layer", say("details.layer.of", status)]);
  const heat = (now, target) => (target ? say("details.target", { now: Math.round(now), target: Math.round(target) }) : `${Math.round(now)} °C`);
  if (status.nozzle != null) rows.push(["details.nozzle", heat(status.nozzle, status.nozzleTarget)]);
  if (status.bed != null) rows.push(["details.bed", heat(status.bed, status.bedTarget)]);
  if (status.problems) rows.push(["details.errors", status.problems.map(helpFor)]);
  return rows.flatMap(([key, value]) => {
    const term = document.createElement("dt");
    const text = document.createElement("dd");
    term.textContent = say(key);
    text.append(...[value].flat());
    return [term, text];
  });
}

// markOf is the colour of the dot beside a state. The words always say the same.
function markOf(status) {
  if (status.problems) return "help";
  return { idle: "good", finished: "good", preparing: "busy", printing: "busy", paused: "wait", failed: "wait" }[status.state] ?? "off";
}

function drawPrinter(card, { id, name, status, skippable }) {
  const link = $(".name a", card);
  link.textContent = name;
  // In the overview the whole card leads to the page of the printer.
  if (current) link.removeAttribute("href");
  else link.href = `#${id}`;
  card.hidden = Boolean(current) && id !== current;
  card.dataset.mark = markOf(status);
  const title = say(`state.${status.state}`);
  // Screen readers read the state again whenever it is written, so it is written only when it changed.
  if ($(".state", card).textContent !== title) $(".state", card).textContent = title;
  $(".problem", card).hidden = !status.problems;
  $(".problem", card).textContent = problemText(status.problems);
  // The printer keeps the values of its last print until the next one. They only matter while it prints.
  const ended = ["finished", "failed"].includes(status.state);
  $(".next", card).hidden = !ended || !current;
  $(".job", card).hidden = ended || status.progress == null;
  $(".title", card).textContent = status.job ?? "";
  $(".percent", card).textContent = `${status.progress ?? 0} %`;
  $("progress", card).value = status.progress ?? 0;
  $(".finish", card).textContent = status.finishAt ? finishText(status.finishAt) : "";
  const rows = details(status);
  $(".facts", card).hidden = !current || rows.length === 0;
  // The links in it keep the focus of the keyboard as long as nothing changes.
  const list = document.createElement("dl");
  list.append(...rows);
  if (!list.isEqualNode($("dl", card))) $("dl", card).replaceWith(list);
  drawSlots($(".slots", card), current ? status.slots : []);
  const offline = status.state === "offline";
  card.dataset.offline = offline;
  // The overview keeps the place of the picture, so the cards look alike.
  $("figure", card).hidden = offline && Boolean(current);
  if (offline) noPicture($("figure", card), say("camera.none"));
  const light = $(".light", card);
  light.hidden = offline || !current || status.light == null;
  light.textContent = say(status.light ? "light.off" : "light.on");
  light.dataset.on = Boolean(status.light);
  $(".stored", card).hidden = offline || !current;
  $(".printed", card).hidden = !current;
  drawActions(card, id, status.state, skippable);
  $(".actions", card).hidden = !current || !$(".actions", card).children.length;
}

// choosePage finds out whether the address names the files or a printer. Nothing stands for the overview.
function choosePage() {
  atFiles = location.hash.slice(1) === FILES;
  const named = atFiles ? "" : printers.length === 1 ? printers[0].id : location.hash.slice(1);
  const before = current;
  current = printers.some(({ id }) => id === named) ? named : "";
  if (current && current !== before) preferPrinter(current);
}

addEventListener("hashchange", () => {
  closeMenu();
  draw();
  scrollTo({ top: 0 });
});

// drawActions shows what can be done with the print. The buttons are made anew only when the choice or the language
// changed, so a question on one of them stays.
function drawActions(card, id, state, skippable) {
  const place = $(".actions", card);
  const shown = `${state} ${Boolean(skippable)} ${document.documentElement.lang}`;
  if (place.dataset.shown === shown) return;
  place.dataset.shown = shown;
  const act = (action, pressed) => async () => {
    for (const button of place.children) button.disabled = true;
    await attempt($(".failed", card), () => during(pressed, say("print.moment"), async () => {
      await ask("POST", `api/printers/${encodeURIComponent(id)}/${action}`);
      // The printer takes a moment until it does what it said.
      for (let tries = 0; tries < 15; tries++) {
        await loadPrinters();
        if (printers.find((printer) => printer.id === id)?.status.state !== state) return;
        await wait(1);
      }
    }));
    for (const button of place.children) button.disabled = false;
  };
  const make = (text) => {
    const button = document.createElement("button");
    button.textContent = text;
    return button;
  };
  const buttons = [];
  if (state === "printing") {
    const pause = make(say("print.pause"));
    pause.onclick = act("pause", pause);
    buttons.push(pause);
  }
  if (state === "paused") {
    const resume = make(say("print.resume"));
    resume.className = "main";
    resume.onclick = act("resume", resume);
    buttons.push(resume);
  }
  if (skippable) {
    const skip = make(say("skip"));
    skip.onclick = () => openSkip(id);
    buttons.push(skip);
  }
  if (["preparing", "printing", "paused"].includes(state)) {
    const stop = make(say("print.stop"));
    askTwice(stop, say("print.stop.sure"), act("stop", stop));
    buttons.push(stop);
  }
  place.replaceChildren(...buttons);
}

// switchLight turns the light into the other state than the one the button shows.
async function switchLight(button, card, id) {
  button.disabled = true;
  await attempt($(".failed", card), async () => {
    await ask("POST", `api/printers/${encodeURIComponent(id)}/light`, { on: button.dataset.on !== "true" });
    await loadPrinters();
  });
  button.disabled = false;
}

function draw() {
  choosePage();
  const inside = state.ready && state.signedIn;
  const form = inside && printers.loaded && (printers.length === 0 || adding);
  const pages = inside && printers.length > 0 && !adding;
  $("header").hidden = !inside;
  $("#setup").hidden = state.ready !== false;
  $("#login").hidden = !state.ready || state.signedIn;
  $("#add").hidden = !form;
  $("#files").hidden = !pages || !atFiles;
  $("#add-cancel").hidden = printers.length === 0;
  document.body.dataset.page = !inside ? "welcome" : !pages ? "form" : atFiles ? "files" : current ? "printer" : "overview";
  drawMenu(pages, printers.map(({ id, name, status }) => ({ id, name, mark: markOf(status) })), { atFiles, current });

  const place = $("#printers");
  place.hidden = !pages || atFiles;
  for (const card of [...place.children]) {
    if (!printers.some(({ id }) => id === card.dataset.id)) card.remove();
  }
  for (const printer of printers) {
    let card = [...place.children].find((held) => held.dataset.id === printer.id);
    if (!card) {
      card = $("#printer").content.cloneNode(true).firstElementChild;
      card.dataset.id = printer.id;
      place.append(card);
      $(".stored", card).addEventListener("click", () => openStorage(printer.id));
      $(".light", card).addEventListener("click", ({ target }) => switchLight(target, card, printer.id));
      $(".printed", card).addEventListener("click", openPrints);
    }
    drawPrinter(card, printer);
  }
}

// drawList shows the printers in the settings, each with a button to remove it.
function drawList() {
  $("#printer-list").replaceChildren(...printers.map(({ id, name }) => {
    const row = $("#listed-printer").content.cloneNode(true).firstElementChild;
    $("strong", row).textContent = name;
    const button = $("button", row);
    button.title = `${say("settings.remove")}: ${name}`;
    button.setAttribute("aria-label", button.title);
    button.addEventListener("click", () => attempt(settingsError, async () => {
      if (!await confirmed(say("settings.remove.sure", { name }), say("settings.remove"))) return;
      await ask("DELETE", `api/printers/${encodeURIComponent(id)}`);
      await loadPrinters();
      drawList();
    }));
    return row;
  }));
}

async function loadPrinters() {
  printers = (await ask("GET", "api/printers")).printers;
  printers.loaded = true;
  usePrinters(printers);
  draw();
}

// Rounds

const watching = () => state.signedIn && !document.hidden;

async function followPrinters() {
  for (;;) {
    if (watching()) {
      try {
        await loadPrinters();
        await loadFiles();
        show($("#notice"));
      } catch (problem) {
        if (state.signedIn) show($("#notice"), problem);
      }
    }
    await wait(3);
  }
}

// followCameras asks every camera for itself, so a slow one does not hold up the others.
async function followCameras() {
  const asked = new Set();
  for (;;) {
    const cards = $("#printers").hidden ? [] : [...$("#printers").children].filter((card) => !card.hidden && card.dataset.offline !== "true" && !asked.has(card));
    if (watching()) {
      for (const card of cards) {
        asked.add(card);
        loadPicture($("figure", card), card.dataset.id).finally(() => asked.delete(card));
      }
    }
    await wait(1);
  }
}

// Forms

// onSend carries out a form, with a text on its button meanwhile if there is one.
function onSend(selector, action, waiting) {
  const form = $(selector);
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const button = $("button.main", form);
    button.disabled = true;
    await attempt($(".error", form), () => during(button, waiting && say(waiting), async () => {
      await action(Object.fromEntries(new FormData(form)));
      form.reset();
    }));
    button.disabled = false;
  });
}

async function enter() {
  await refresh();
  await loadPrinters();
  await loadFiles();
}

onSend("#setup", async (values) => {
  await ask("POST", "api/setup", values);
  await enter();
});
onSend("#login", async (values) => {
  await ask("POST", "api/login", values);
  await enter();
});
onSend("#add", async (values) => {
  const { id } = await ask("POST", "api/printers", values);
  adding = false;
  await loadPrinters();
  location.hash = id;
}, "add.wait");

// drawMakerHint shows only what matters for the printers of the chosen maker.
function drawMakerHint() {
  for (const hint of document.querySelectorAll("[data-maker]")) hint.hidden = hint.dataset.maker !== $("#makers").value;
}
$("#makers").addEventListener("change", drawMakerHint);

$("#add-cancel").addEventListener("click", () => {
  adding = false;
  draw();
});
function openSettings() {
  drawList();
  show(settingsError);
  // The box says nothing before its state is known.
  $("#heat-one").disabled = true;
  $("#settings").showModal();
  attempt(settingsError, async () => {
    await loadToken();
    $("#heat-one").checked = (await ask("GET", "api/settings")).heatOne;
    $("#heat-one").disabled = false;
  });
}
$("#heat-one").addEventListener("change", ({ target }) => attempt(settingsError, async () => {
  const wanted = target.checked;
  target.disabled = true;
  try {
    await ask("PUT", "api/settings", { heatOne: wanted });
  } catch (problem) {
    target.checked = !wanted;
    throw problem;
  } finally {
    target.disabled = false;
  }
  await loadPrinters();
}));
$("#open-settings").addEventListener("click", openSettings);
$("#open-update").addEventListener("click", () => {
  openSettings();
  $("#update").scrollIntoView();
});
$("#close-settings").addEventListener("click", () => $("#settings").close());
function hideToken() {
  $("#token").hidden = true;
  $("#token input").value = "";
}
$("#settings").addEventListener("close", hideToken);
$("#open-add").addEventListener("click", () => {
  adding = true;
  $("#settings").close();
  draw();
  $("#add input").focus();
});
async function newToken() {
  await attempt(settingsError, async () => {
    const { token } = await ask("POST", "api/token");
    // Closed settings must not show it to the next one who opens them.
    if (!$("#settings").open) return;
    $("#token input").value = token;
    $("#token").hidden = false;
    await loadToken();
    $("#token input").select();
  });
}

// loadToken shows whether programs have access. Replacing or deleting a token is asked about first, since the programs
// with the old one lose their access.
async function loadToken() {
  const { exists } = await ask("GET", "api/token");
  $("#token-state").textContent = say(exists ? "settings.token.exists" : "settings.token.none");
  $("#token-state").dataset.mark = exists ? "good" : "off";
  const make = $("#new-token");
  make.textContent = say(exists ? "settings.token.replace" : "settings.token.new");
  make.onclick = async () => {
    if (!exists || await confirmed(say("settings.token.replace.sure"), say("settings.token.replace"))) await newToken();
  };
  $("#remove-token").hidden = !exists;
}

$("#remove-token").addEventListener("click", () => attempt(settingsError, async () => {
  if (!await confirmed(say("settings.token.remove.sure"), say("settings.token.remove"))) return;
  await ask("DELETE", "api/token");
  hideToken();
  await loadToken();
}));

$("#logout").addEventListener("click", () => attempt(settingsError, async () => {
  await ask("POST", "api/logout");
  $("#settings").close();
  await refresh();
}));

// refresh asks who this device is to the server.
async function refresh() {
  state = await (await fetch("api/state")).json();
  if (state.signedIn) {
    await loadUpdate(state.version).catch(() => {});
  } else {
    hideUpdate();
    printers = [];
    for (const dialog of document.querySelectorAll("dialog")) dialog.close();
  }
  draw();
}
onSignedOut(refresh);

await refresh();
await speak(chosenLanguage());
followPrinters();
followCameras();
