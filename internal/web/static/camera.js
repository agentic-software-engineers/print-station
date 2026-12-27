// The picture of the camera of a printer.

import { $, say } from "./core.js";

// noPicture shows a text in a figure instead of a picture.
export function noPicture(figure, text) {
  const caption = $("figcaption", figure);
  $("img", figure).hidden = true;
  caption.hidden = false;
  caption.textContent = text;
}

// loadPicture swaps the picture in a figure once the new one is here, so nothing flickers.
export async function loadPicture(figure, id) {
  const image = $("img", figure);
  try {
    const response = await fetch(`api/printers/${encodeURIComponent(id)}/camera`);
    if (!response.ok) throw new Error();
    const before = image.src;
    image.src = URL.createObjectURL(await response.blob());
    await image.decode();
    if (before) URL.revokeObjectURL(before);
    image.hidden = false;
    $("figcaption", figure).hidden = true;
  } catch {
    noPicture(figure, say("camera.none"));
  }
}
