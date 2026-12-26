// The page of Print Station: it asks the interface of the server and shows what it says.

const $ = (selector, from = document) => from.querySelector(selector);

let texts = {};
let state = { languages: [], makers: [] };
let printers = [];
// adding says whether the form for another printer is open.
let adding = false;

// say is a text in the chosen language, with its {values} filled in.
const say = (key, values = {}) => (texts[key] ?? key).replace(/\{(\w+)\}/g, (_, name) => values[name]);

// ask sends a request to the interface and gives its answer. An error carries the key of its text.
async function ask(method, path, body) {
  let response;
  try {
    response = await fetch(path, { method, body: body && JSON.stringify(body) });
  } catch {
    throw new Error("network");
  }
  const answer = await response.json().catch(() => ({ error: "internal" }));
  if (response.ok) return answer;
  if (response.status === 401) await refresh();
  throw new Error(answer.error);
}

function show(place, problem) {
  place.hidden = !problem;
  place.textContent = problem ? say(`error.${problem.message}`) : "";
}

// Languages

function chosenLanguage() {
  const known = state.languages.map((language) => language.code);
  const wanted = [localStorage.getItem("language"), ...navigator.languages.map((code) => code.split("-")[0])];
  return wanted.find((code) => known.includes(code)) ?? "en";
}

async function speak(code) {
  texts = await (await fetch(`lang/${code}.json`)).json();
  document.documentElement.lang = code;
  document.title = say("title");
  translate(document);
  translate($("#printer").content);
  for (const select of [$("#language"), $("#language-top")]) {
    select.replaceChildren(...state.languages.map(({ code: value, name }) => new Option(name, value, false, value === code)));
  }
  $("#makers").replaceChildren(...state.makers.map(({ type, name }) => new Option(name, type)));
  $("#version").textContent = say("settings.version", { version: state.version });
  draw();
  drawList();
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

function drawPrinter(card, { name, status }) {
  $(".name", card).textContent = name;
  const title = say(`state.${status.state}`);
  // Screen readers read the state again whenever it is written, so it is written only when it changed.
  if ($(".state", card).textContent !== title) $(".state", card).textContent = title;
  $(".problem", card).hidden = !status.errors;
  $(".job", card).hidden = status.progress == null;
  $(".title", card).textContent = status.job ?? "";
  $(".percent", card).textContent = `${status.progress ?? 0} %`;
  $("progress", card).value = status.progress ?? 0;
  $(".finish", card).hidden = !status.finishAt;
  $(".finish", card).textContent = status.finishAt ? finishText(status.finishAt) : "";
  const rows = details(status);
  $("details", card).hidden = rows.length === 0;
  $("dl", card).replaceChildren(...rows);
  const offline = status.state === "offline";
  $("figure", card).hidden = offline;
  if (!$("figcaption", card).textContent) $("figcaption", card).textContent = say("camera.wait");
}

function draw() {
  const inside = state.ready && state.signedIn;
  $("#setup").hidden = state.ready !== false;
  $("#login").hidden = !state.ready || state.signedIn;
  $("#open-settings").hidden = !inside;
  $("#language-top").hidden = inside;
  $("#add").hidden = !inside || !printers.loaded || (printers.length > 0 && !adding);
  $("#add-cancel").hidden = printers.length === 0;

  const place = $("#printers");
  place.hidden = !inside;
  for (const card of [...place.children]) {
    if (!printers.some(({ id }) => id === card.dataset.id)) card.remove();
  }
  for (const printer of printers) {
    let card = [...place.children].find((held) => held.dataset.id === printer.id);
    if (!card) {
      card = $("#printer").content.cloneNode(true).firstElementChild;
      card.dataset.id = printer.id;
      place.append(card);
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
    button.addEventListener("click", async () => {
      if (!button.dataset.sure) {
        button.dataset.sure = "yes";
        button.textContent = say("settings.remove.sure");
        return;
      }
      await attempt($("#settings > .error"), async () => {
        await ask("DELETE", `api/printers/${encodeURIComponent(id)}`);
        await loadPrinters();
        drawList();
      });
    });
    row.append(name, button);
    return row;
  }));
}

async function loadPrinters() {
  printers = (await ask("GET", "api/printers")).printers;
  printers.loaded = true;
  draw();
}

// loadPicture swaps the picture once the new one is here, so nothing flickers.
async function loadPicture(card) {
  const image = $("figure img", card);
  const caption = $("figcaption", card);
  try {
    const response = await fetch(`api/printers/${encodeURIComponent(card.dataset.id)}/camera`);
    if (!response.ok) throw new Error();
    const before = image.src;
    image.src = URL.createObjectURL(await response.blob());
    await image.decode();
    if (before) URL.revokeObjectURL(before);
    image.hidden = false;
    caption.hidden = true;
  } catch {
    image.hidden = true;
    caption.hidden = false;
    caption.textContent = say("camera.none");
  }
}

// Rounds

const wait = (seconds) => new Promise((done) => setTimeout(done, seconds * 1000));
const watching = () => state.signedIn && !document.hidden;

async function followPrinters() {
  for (;;) {
    if (watching()) {
      try {
        await loadPrinters();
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
    const cards = [...$("#printers").children].filter((card) => !$("figure", card).hidden);
    if (watching()) await Promise.all(cards.map(loadPicture));
    await wait(1);
  }
}

// Forms

// attempt does something and shows in the given place what went wrong.
async function attempt(place, action) {
  show(place);
  try {
    await action();
  } catch (problem) {
    show(place, problem);
  }
}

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
  await ask("POST", "api/printers", values);
  adding = false;
  await loadPrinters();
});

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
  }
  draw();
}

await refresh();
await speak(chosenLanguage());
followPrinters();
followCameras();
