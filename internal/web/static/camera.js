// The picture of the camera of a printer.

import { $, say } from "./core.js";

// noPicture shows a text in a figure instead of a picture.
export function noPicture(figure, text) {
  const caption = $("figcaption", figure);
  $("img", figure).hidden = true;
  caption.hidden = false;
  caption.textContent = text;
}

// loadPicture swaps the picture in a figure once the new one is here, so nothing flickers. A picture that comes when the
// figure no longer wants it is not shown.
export async function loadPicture(figure, id, wanted = () => true) {
  const image = $("img", figure);
  try {
    const response = await fetch(`api/printers/${encodeURIComponent(id)}/camera`);
    if (!response.ok) throw new Error();
    const picture = await response.blob();
    if (!wanted()) return;
    const before = image.src;
    image.src = URL.createObjectURL(picture);
    await image.decode();
    if (before) URL.revokeObjectURL(before);
    if (!wanted()) return;
    image.hidden = false;
    $("figcaption", figure).hidden = true;
  } catch {
    if (wanted()) noPicture(figure, say("camera.none"));
  }
}
