// What every part of the page needs: elements, texts and questions to the server.

export const $ = (selector, from = document) => from.querySelector(selector);

let texts = {};

export const useTexts = (loaded) => { texts = loaded; };

// say is a text in the chosen language, with its {values} filled in.
export const say = (key, values = {}) => (texts[key] ?? key).replace(/\{(\w+)\}/g, (_, name) => values[name]);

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

// attempt does something and shows in the given place what went wrong.
export async function attempt(place, action) {
  show(place);
  try {
    await action();
  } catch (problem) {
    show(place, problem);
  }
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
