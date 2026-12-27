// The page of Print Station: it asks the interface of the server and shows what it says.

import { loadPicture, noPicture } from "./camera.js";
import { $, ask, askTwice, attempt, during, onSignedOut, press, say, show, translate, useTexts, wait } from "./core.js";
import { drawFiles, loadFiles } from "./files.js";
import { preferPrinter, usePrinters } from "./print.js";
import { openStorage } from "./storage.js";
import { drawUpdate, hideUpdate, loadUpdate } from "./update.js";

const settingsError = $("#settings > .error");

let state = { languages: [], makers: [] };
let printers = [];
// adding says whether the form for another printer is open.
let adding = false;
// current is the printer whose page is open, and empty in the overview.
let current = "";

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
  for (const select of [$("#language"), $("#language-top")]) {
    select.replaceChildren(...state.languages.map(({ code: value, name }) => new Option(name, value, false, value === code)));
  }
  $("#makers").replaceChildren(...state.makers.map(({ type, name }) => new Option(name, type)));
  drawMakerHint();
  $("#version").textContent = say("settings.version", { version: state.version });
  drawUpdate();
  draw();
  drawList();
  usePrinters(printers);
  if ($("#settings").open) await attempt(settingsError, loadToken);
}

for (const select of [$("#language"), $("#language-top")]) {
  select.addEventListener("change", () => {
    localStorage.setItem("language", select.value);
    speak(select.value);
  });
}

// Look

function drawLooks() {
  const chosen = localStorage.getItem("look") ?? "";
  for (const button of $("#looks").children) press(button, button.dataset.look === chosen);
}

for (const button of $("#looks").children) {
  button.addEventListener("click", () => {
    const { look } = button.dataset;
    if (look) localStorage.setItem("look", look);
    else localStorage.removeItem("look");
    document.documentElement.style.colorScheme = look;
    drawLooks();
  });
}
drawLooks();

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

function details(status) {
  const rows = [];
  if (status.layer != null && status.layers) rows.push(["details.layer", say("details.layer.of", status)]);
  const heat = (now, target) => (target ? say("details.target", { now: Math.round(now), target: Math.round(target) }) : `${Math.round(now)} °C`);
  if (status.nozzle != null) rows.push(["details.nozzle", heat(status.nozzle, status.nozzleTarget)]);
  if (status.bed != null) rows.push(["details.bed", heat(status.bed, status.bedTarget)]);
  if (status.errors) rows.push(["details.errors", status.errors.join(", ")]);
  return rows.flatMap(([key, value]) => {
    const term = document.createElement("dt");
    const text = document.createElement("dd");
    term.textContent = say(key);
    text.textContent = value;
    return [term, text];
  });
}

// markOf is the colour of the dot beside a state. The words always say the same.
function markOf(status) {
  if (status.errors) return "help";
  return { idle: "good", finished: "good", preparing: "busy", printing: "busy", paused: "wait", failed: "wait" }[status.state] ?? "off";
}

function drawPrinter(card, { id, name, status }) {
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
  $(".problem", card).hidden = !status.errors;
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
  $("dl", card).replaceChildren(...rows);
  const offline = status.state === "offline";
  card.dataset.offline = offline;
  // The overview keeps the place of the picture, so the cards look alike.
  $("figure", card).hidden = offline && Boolean(current);
  if (offline) noPicture($("figure", card), say("camera.none"));
  $(".stored", card).hidden = offline || !current;
  drawActions(card, id, status.state);
  $(".actions", card).hidden = !current || !$(".actions", card).children.length;
}

// drawTabs shows the menu. It is made anew only when something in it changed, so it keeps the focus.
function drawTabs(visible) {
  const place = $("#tabs");
  place.hidden = !visible;
  const entries = [{ id: "", name: say("tabs.overview") }, ...printers.map(({ id, name, status }) => ({ id, name, mark: markOf(status) }))];
  const shown = JSON.stringify([current, entries]);
  if (place.dataset.shown === shown) return;
  place.dataset.shown = shown;
  place.replaceChildren(...entries.map(({ id, name, mark }) => {
    const link = document.createElement("a");
    link.href = `#${id}`;
    link.textContent = name;
    if (mark) link.dataset.mark = mark;
    if (id === current) link.setAttribute("aria-current", "page");
    return link;
  }));
  if (visible) $("[aria-current]", place).scrollIntoView({ block: "nearest", inline: "nearest" });
}

// choosePage finds out which printer the address names. Nothing stands for the overview.
function choosePage() {
  const named = printers.length === 1 ? printers[0].id : location.hash.slice(1);
  const before = current;
  current = printers.some(({ id }) => id === named) ? named : "";
  if (current && current !== before) preferPrinter(current);
}

addEventListener("hashchange", () => {
  draw();
  scrollTo({ top: 0 });
});

// drawActions shows what can be done with the print. The buttons are made anew only when the state or the language
// changed, so a question on one of them stays.
function drawActions(card, id, state) {
  const place = $(".actions", card);
  const shown = `${state} ${document.documentElement.lang}`;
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
  if (["preparing", "printing", "paused"].includes(state)) {
    const stop = make(say("print.stop"));
    askTwice(stop, say("print.stop.sure"), act("stop", stop));
    buttons.push(stop);
  }
  place.replaceChildren(...buttons);
}

function draw() {
  choosePage();
  const inside = state.ready && state.signedIn;
  const form = inside && printers.loaded && (printers.length === 0 || adding);
  const pages = inside && printers.length > 0 && !adding;
  $("#setup").hidden = state.ready !== false;
  $("#login").hidden = !state.ready || state.signedIn;
  $("#open-settings").hidden = !inside;
  $("#language-top").hidden = inside;
  $("#add").hidden = !form;
  $("#files").hidden = !pages;
  $("#add-cancel").hidden = printers.length === 0;
  document.body.dataset.page = !pages ? "form" : current ? "printer" : "overview";
  drawTabs(pages && printers.length > 1);

  const place = $("#printers");
  place.hidden = !pages;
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
    }
    drawPrinter(card, printer);
  }
}

// drawList shows the printers in the settings. Removing one takes a second press.
function drawList() {
  $("#printer-list").replaceChildren(...printers.map(({ id, name }) => {
    const row = document.createElement("li");
    const button = document.createElement("button");
    button.textContent = say("settings.remove");
    askTwice(button, say("settings.remove.sure"), () => attempt(settingsError, async () => {
      await ask("DELETE", `api/printers/${encodeURIComponent(id)}`);
      await loadPrinters();
      drawList();
    }));
    row.append(name, button);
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
    const cards = [...$("#printers").children].filter((card) => !card.hidden && card.dataset.offline !== "true" && !asked.has(card));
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
  $("#settings").showModal();
  attempt(settingsError, loadToken);
}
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

// loadToken shows whether programs have access. Replacing or deleting a token takes a second press, since the programs
// with the old one lose their access.
async function loadToken() {
  const { exists } = await ask("GET", "api/token");
  $("#token-state").textContent = say(exists ? "settings.token.exists" : "settings.token.none");
  $("#token-state").dataset.mark = exists ? "good" : "off";
  const make = $("#new-token");
  make.textContent = say(exists ? "settings.token.replace" : "settings.token.new");
  if (exists) askTwice(make, say("settings.token.replace.sure"), newToken);
  else make.onclick = newToken;
  const remove = $("#remove-token");
  remove.hidden = !exists;
  remove.textContent = say("settings.token.remove");
  askTwice(remove, say("settings.token.remove.sure"), () => attempt(settingsError, async () => {
    await ask("DELETE", "api/token");
    hideToken();
    await loadToken();
  }));
}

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
