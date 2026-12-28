// What every part of the page needs: elements, texts and questions to the server.

export const $ = (selector, from = document) => from.querySelector(selector);

let texts = {};

export const useTexts = (loaded) => { texts = loaded; };

// say is a text in the chosen language, with its {values} filled in.
export const say = (key, values = {}) => (texts[key] ?? key).replace(/\{(\w+)\}/g, (_, name) => values[name]);

// translate fills in the texts that the page names in its attributes.
export function translate(root) {
  for (const element of root.querySelectorAll("[data-text]")) element.textContent = say(element.dataset.text);
  for (const element of root.querySelectorAll("[data-example]")) element.placeholder = say(element.dataset.example);
  for (const element of root.querySelectorAll("[data-label]")) {
    element.setAttribute("aria-label", say(element.dataset.label));
    if (element.matches(".icon, .tool")) element.title = say(element.dataset.label);
  }
  for (const element of root.querySelectorAll("[data-alt]")) element.alt = say(element.dataset.alt);
}

export const wait = (seconds) => new Promise((done) => setTimeout(done, seconds * 1000));

let signedOut = async () => {};

export const onSignedOut = (action) => { signedOut = action; };

// ask sends a request to the interface and gives its answer. An error carries the key of its text.
export async function ask(method, path, body) {
  let response;
  try {
    response = await fetch(path, { method, body: body instanceof Blob ? body : body && JSON.stringify(body) });
  } catch {
    throw new Error("network");
  }
  const answer = await response.json().catch(() => ({ error: "internal" }));
  if (response.ok) return answer;
  if (response.status === 401) await signedOut();
  throw new Error(answer.error);
}

export function show(place, problem) {
  place.hidden = !problem;
  place.textContent = problem ? say(`error.${problem.message}`) : "";
}

// press shows whether a button that stays down is pressed.
export const press = (button, on) => button.setAttribute("aria-pressed", String(on));

// attempt does something and shows in the given place what went wrong.
export async function attempt(place, action) {
  show(place);
  try {
    await action();
  } catch (problem) {
    show(place, problem);
  }
}

// during shows on an element that something goes on, with a text of its own if there is one, until the action ends.
export async function during(element, text, action) {
  const before = element.textContent;
  if (text) element.textContent = text;
  element.setAttribute("aria-busy", "true");
  try {
    return await action();
  } finally {
    element.removeAttribute("aria-busy");
    // Whoever wrote something else meanwhile knows better.
    if (text && element.textContent === text) element.textContent = before;
  }
}

// confirmed asks a question in a window of its own, and says whether the answer is yes.
export function confirmed(question, yes) {
  const dialog = $("#ask");
  $("#ask-text").textContent = question;
  $("#ask-yes").textContent = yes;
  dialog.returnValue = "";
  dialog.showModal();
  return new Promise((done) => {
    dialog.addEventListener("close", () => done(dialog.returnValue === "yes"), { once: true });
  });
}

// askTwice runs the action of a button on its second press, and shows a question after the first.
export function askTwice(button, question, action) {
  const text = button.textContent;
  delete button.dataset.sure;
  button.onclick = () => {
    if (button.dataset.sure) {
      delete button.dataset.sure;
      button.textContent = text;
      action();
      return;
    }
    button.dataset.sure = "yes";
    button.textContent = question;
  };
}
