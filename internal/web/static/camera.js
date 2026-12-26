// The picture of the camera of a printer.

import { $, say } from "./core.js";

// loadPicture swaps the picture in a figure once the new one is here, so nothing flickers.
export async function loadPicture(figure, id) {
  const image = $("img", figure);
  const caption = $("figcaption", figure);
  try {
    const response = await fetch(`api/printers/${encodeURIComponent(id)}/camera`);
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
