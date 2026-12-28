// A newer version: the hint in the menu, and the update in the settings.

import { $, ask, attempt, confirmed, during, say, wait } from "./core.js";

let version = "";
let newer = "";
// checked says whether someone looked for updates since the page was opened.
let checked = false;
let running = false;

export function drawUpdate() {
  $("#open-update").hidden = !newer;
  $("#update-go").hidden = !newer;
  const text = running ? "update.wait" : newer ? "update.newer" : checked ? "update.newest" : "update.current";
  $("#update-state").setAttribute("aria-busy", String(running));
  $("#update-state").textContent = say(text, { version, newer });
  for (const button of [$("#update-go"), $("#update-check")]) button.disabled = running;
}

// loadUpdate asks the server what it found when it started.
export async function loadUpdate(current) {
  version = current;
  ({ newer } = await ask("GET", "api/update"));
  drawUpdate();
}

export function hideUpdate() {
  newer = "";
  drawUpdate();
}

$("#update-check").addEventListener("click", () => attempt($("#update-error"), async () => {
  $("#update-check").disabled = true;
  try {
    ({ newer } = await during($("#update-check"), "", () => ask("POST", "api/update/check")));
    checked = true;
  } finally {
    drawUpdate();
  }
}));

$("#update-go").addEventListener("click", () => attempt($("#update-error"), async () => {
  if (!await confirmed(say("update.sure", { newer }), say("update.go"))) return;
  running = true;
  drawUpdate();
  try {
    await ask("POST", "api/update");
    await comeBack();
  } finally {
    running = false;
    drawUpdate();
  }
}));

// comeBack waits until the new version answers and loads its page.
async function comeBack() {
  for (let tries = 0; tries < 40; tries++) {
    await wait(1);
    const state = await ask("GET", "api/state").catch(() => ({}));
    if (state.version && state.version !== version) {
      location.reload();
      await wait(10);
    }
  }
  throw new Error("update_late");
}
