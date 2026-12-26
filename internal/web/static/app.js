// The page of Print Station: it asks the interface of the server and shows what it says.

import { loadPicture } from "./camera.js";
import { $, ask, askTwice, attempt, onSignedOut, say, show, useTexts, wait } from "./core.js";
import { drawFiles, loadFiles, openFile } from "./files.js";
import { preferPrinter, usePrinters } from "./print.js";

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
  draw();
  drawList();
  usePrinters(printers);
}

function translate(root) {
  for (const element of root.querySelectorAll("[data-text]")) element.textContent = say(element.dataset.text);
  for (const element of root.querySelectorAll("[data-example]")) element.placeholder = say(element.dataset.example);
  for (const element of root.querySelectorAll("[data-label]")) element.setAttribute("aria-label", say(element.dataset.label));
  for (const element of root.querySelectorAll("[data-alt]")) element.alt = say(element.dataset.alt);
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
  for (const button of $("#looks").children) button.setAttribute("aria-pressed", String(button.dataset.look === chosen));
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
  if (offline) {
    $("figure img", card).hidden = true;
    $("figcaption", card).hidden = false;
    $("figcaption", card).textContent = say("camera.none");
  }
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
  const act = (action) => async () => {
    for (const button of place.children) button.disabled = true;
    await attempt($(".failed", card), async () => {
      await ask("POST", `api/printers/${encodeURIComponent(id)}/${action}`);
      await loadPrinters();
    });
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
    pause.onclick = act("pause");
    buttons.push(pause);
  }
  if (state === "paused") {
    const resume = make(say("print.resume"));
    resume.className = "main";
    resume.onclick = act("resume");
    buttons.push(resume);
  }
  if (["preparing", "printing", "paused"].includes(state)) {
    const stop = make(say("print.stop"));
    askTwice(stop, say("print.stop.sure"), act("stop"));
    buttons.push(stop);
  }
  place.replaceChildren(...buttons);
}

// loadStored lists the files on the printer. A tap on one brings it here and opens it.
async function loadStored(card) {
  const at = `api/printers/${encodeURIComponent(card.dataset.id)}/files`;
  const place = $(".stored .error", card);
  const hint = $(".stored .hint", card);
  const list = $(".stored ul", card);
  list.replaceChildren();
  hint.hidden = false;
  hint.textContent = say("stored.wait");
  await attempt(place, async () => {
    const { files } = await ask("GET", at);
    hint.textContent = files.length ? "" : say("stored.none");
    list.replaceChildren(...files.map(({ path, name, size }) => {
      const row = document.createElement("li");
      const button = document.createElement("button");
      const title = document.createElement("span");
      const note = document.createElement("small");
      title.textContent = name;
      note.textContent = say("stored.size", { size: Math.max(0.1, size / 1e6).toLocaleString(document.documentElement.lang, { maximumFractionDigits: 1 }) });
      button.append(title, note);
      button.addEventListener("click", async () => {
        const text = note.textContent;
        for (const other of list.querySelectorAll("button")) other.disabled = true;
        note.textContent = say("files.wait");
        await attempt(place, async () => {
          const file = await ask("POST", at, { path });
          await loadFiles();
          openFile(file);
        });
        note.textContent = text;
        for (const other of list.querySelectorAll("button")) other.disabled = false;
      });
      row.append(button);
      return row;
    }));
  });
  hint.hidden = !hint.textContent || !place.hidden;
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
      $(".stored", card).addEventListener("toggle", () => {
        if ($(".stored", card).open) loadStored(card);
      });
    }
    translate(card);
    drawPrinter(card, printer);
  }
}

// drawList shows the printers in the settings. Removing one takes a second press.
function drawList() {
  $("#printer-list").replaceChildren(...printers.map(({ id, name }) => {
    const row = document.createElement("li");
    const button = document.createElement("button");
    button.textContent = say("settings.remove");
    askTwice(button, say("settings.remove.sure"), () => attempt($("#settings > .error"), async () => {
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

async function followCameras() {
  for (;;) {
    const cards = [...$("#printers").children].filter((card) => !card.hidden && card.dataset.offline !== "true");
    if (watching()) await Promise.all(cards.map((card) => loadPicture($("figure", card), card.dataset.id)));
    await wait(1);
  }
}

// Forms

function onSend(selector, action) {
  const form = $(selector);
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const button = $("button.main", form);
    button.disabled = true;
    await attempt($(".error", form), async () => {
      await action(Object.fromEntries(new FormData(form)), button);
      form.reset();
    });
    button.disabled = false;
    translate(form);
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
onSend("#add", async (values, button) => {
  button.textContent = say("add.wait");
  const { id } = await ask("POST", "api/printers", values);
  adding = false;
  await loadPrinters();
  location.hash = id;
});

// drawMakerHint shows only what matters for the printers of the chosen maker.
function drawMakerHint() {
  for (const hint of document.querySelectorAll("[data-maker]")) hint.hidden = hint.dataset.maker !== $("#makers").value;
}
$("#makers").addEventListener("change", drawMakerHint);

$("#add-cancel").addEventListener("click", () => {
  adding = false;
  draw();
});
$("#open-settings").addEventListener("click", () => {
  drawList();
  show($("#settings > .error"));
  $("#settings").showModal();
});
$("#close-settings").addEventListener("click", () => $("#settings").close());
$("#settings").addEventListener("close", () => {
  $("#token").hidden = true;
  $("#token input").value = "";
});
$("#open-add").addEventListener("click", () => {
  adding = true;
  $("#settings").close();
  draw();
  $("#add input").focus();
});
$("#new-token").addEventListener("click", () => attempt($("#settings > .error"), async () => {
  $("#token input").value = (await ask("POST", "api/token")).token;
  $("#token").hidden = false;
  $("#token input").select();
}));
$("#logout").addEventListener("click", () => attempt($("#settings > .error"), async () => {
  await ask("POST", "api/logout");
  $("#settings").close();
  await refresh();
}));

// refresh asks who this device is to the server.
async function refresh() {
  state = await (await fetch("api/state")).json();
  if (!state.signedIn) {
    printers = [];
    $("#settings").close();
    $("#look").close();
    $("#sure").close();
  }
  draw();
}
onSignedOut(refresh);

await refresh();
await speak(chosenLanguage());
followPrinters();
followCameras();
