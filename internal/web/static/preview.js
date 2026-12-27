// The view of a print in 3D, made of the lines the printer will lay down.

import {
  Box3, BoxGeometry, BufferGeometry, Color, CylinderGeometry, DirectionalLight, Float32BufferAttribute, HemisphereLight,
  InstancedMesh, LineBasicMaterial, LineSegments, Matrix4, Mesh, MeshLambertMaterial, OrbitControls, PerspectiveCamera,
  PlaneGeometry, Quaternion, Scene, Vector3, WebGLRenderer,
} from "./lib/three.js";
import { PARTS, REMOVED } from "./line.js";

// The colour of a filament the file says nothing about, and the one of what comes off after the print.
const USUAL = "#27bbe5";
export const REMOVED_COLOUR = "#ff8a1f";
// A coin of one euro, in millimetres.
const COIN = { across: 23.25, thick: 2.33 };

function load(path, signal) {
  return new Promise((done, fail) => {
    const worker = new Worker(new URL("gcode.js", import.meta.url), { type: "module" });
    const end = (model) => {
      worker.terminate();
      signal.removeEventListener("abort", stop);
      if (model && !signal.aborted) done(model);
      else fail(new Error("preview"));
    };
    const stop = () => end();
    worker.onmessage = ({ data }) => end(data);
    worker.onerror = stop;
    signal.addEventListener("abort", stop);
    worker.postMessage(new URL(path, document.baseURI).href);
  });
}

// build makes one long box for every line, all in one object. The box called body holds only what stays after the print.
function build({ lines, filaments }) {
  const count = lines.length / PARTS;
  const mesh = new InstancedMesh(new BoxGeometry(), new MeshLambertMaterial(), count);
  const [box, body] = [new Box3(), new Box3()];
  const [from, to, way, scale] = [new Vector3(), new Vector3(), new Vector3(), new Vector3()];
  const [turn, matrix, ahead] = [new Quaternion(), new Matrix4(), new Vector3(1, 0, 0)];
  const colours = new Map(filaments.map(({ number, colour }) => [number, visible(colour ?? USUAL)]));
  const comesOff = new Color(REMOVED_COLOUR);
  for (let i = 0; i < count; i++) {
    const at = i * PARTS;
    const [width, height, filament] = [lines[at + 6], lines[at + 7], lines[at + 8]];
    from.fromArray(lines, at);
    to.fromArray(lines, at + 3);
    box.expandByPoint(from).expandByPoint(to);
    if (filament !== REMOVED) {
      for (const point of [from, to]) {
        body.expandByPoint(scale.set(point.x - width / 2, point.y - width / 2, point.z - height));
        body.expandByPoint(scale.set(point.x + width / 2, point.y + width / 2, point.z));
      }
    }
    mesh.setColorAt(i, colours.get(filament) ?? comesOff);
    way.subVectors(to, from);
    const length = way.length();
    turn.setFromUnitVectors(ahead, way.normalize());
    // A line is a bit longer than its way, so corners close.
    scale.set(length + width / 2, width, height);
    from.add(to).multiplyScalar(0.5);
    from.z -= height / 2;
    mesh.setMatrixAt(i, matrix.compose(from, turn, scale));
  }
  mesh.frustumCulled = false;
  return { mesh, box, body };
}

// visible is a colour that still shows its shape: plain black would swallow all light.
function visible(colour) {
  const shown = new Color(colour);
  const hsl = shown.getHSL({});
  return shown.setHSL(hsl.h, hsl.s, Math.max(hsl.l, 0.03));
}

// buildGrid makes a floor of squares, one centimetre each, that fades out with the distance from its middle.
function buildGrid(middle, radius) {
  const square = 10;
  const pieces = 24;
  const [points, colours] = [[], []];
  const colour = new Color(0x7d9ba5);
  const [left, front] = [middle.x, middle.y].map((at) => Math.round(at / square) * square);
  const add = (x, y) => {
    points.push(left + x, front + y, -0.1);
    colours.push(colour.r, colour.g, colour.b, Math.max(0, 1 - Math.hypot(x, y) / radius) ** 1.5);
  };
  const count = Math.ceil(radius / square);
  for (let line = -count; line <= count; line++) {
    for (let piece = -pieces; piece < pieces; piece++) {
      const [from, to] = [(piece / pieces) * radius, ((piece + 1) / pieces) * radius];
      add(line * square, from);
      add(line * square, to);
      add(from, line * square);
      add(to, line * square);
    }
  }
  const geometry = new BufferGeometry();
  geometry.setAttribute("position", new Float32BufferAttribute(points, 3));
  geometry.setAttribute("color", new Float32BufferAttribute(colours, 4));
  return new LineSegments(geometry, new LineBasicMaterial({ vertexColors: true, transparent: true, depthWrite: false }));
}

// openPreview draws the print at a path into a box of the page. It ends with the signal.
export async function openPreview(place, path, signal) {
  const model = await load(path, signal);
  const { ends, filaments, removed } = model;
  const { mesh, box, body } = build(model);
  const renderer = new WebGLRenderer({ antialias: true, alpha: true });
  renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
  const scene = new Scene();
  const sun = new DirectionalLight(0xffffff, 2.2);
  sun.position.set(-1, -2, 3);
  scene.add(mesh, sun, new HemisphereLight(0xffffff, 0x24505e, 1.8));

  const middle = box.getCenter(new Vector3());
  const reach = Math.max(box.getSize(new Vector3()).length(), 10);
  const bed = new Mesh(new PlaneGeometry(), new MeshLambertMaterial({ color: 0x56636a, transparent: true, opacity: 0.22, depthWrite: false }));
  const coin = new Mesh(new CylinderGeometry(COIN.across / 2, COIN.across / 2, COIN.thick, 64), new MeshLambertMaterial({ color: 0xd9b44a }));
  coin.rotation.x = Math.PI / 2;
  coin.position.set(middle.x, box.min.y - COIN.across / 2 - 6, COIN.thick / 2);
  coin.visible = false;
  // layBed fits the bed below everything there is to see.
  const layBed = () => {
    const all = coin.visible ? box.clone().expandByObject(coin) : box;
    const [size, center] = [all.getSize(new Vector3()), all.getCenter(new Vector3())];
    bed.scale.set(size.x + 24, size.y + 24, 1);
    bed.position.set(center.x, center.y, -0.05);
    return size.length();
  };
  layBed();
  const grid = buildGrid(middle, Math.max(reach * 2.5, 120));
  scene.add(grid, bed, coin);

  const camera = new PerspectiveCamera(35, 1, reach / 100, reach * 20);
  camera.up.set(0, 0, 1);
  const controls = new OrbitControls(camera, renderer.domElement);
  controls.target.copy(middle);
  controls.maxPolarAngle = Math.PI / 2;
  controls.enablePan = false;

  const draw = () => renderer.render(scene, camera);
  controls.addEventListener("change", draw);
  let placed = false;
  // A narrow view needs more distance to show the same.
  const farther = () => 1 / Math.min(1, camera.aspect);
  const resize = new ResizeObserver(() => {
    const { clientWidth: width, clientHeight: height } = place;
    if (!width || !height) return;
    renderer.setSize(width, height);
    const before = farther();
    camera.aspect = width / height;
    camera.updateProjectionMatrix();
    if (!placed) {
      placed = true;
      camera.position.copy(middle).addScaledVector(new Vector3(-0.55, -1, 0.7).normalize(), reach * 1.75 * farther());
      controls.minDistance = reach / 4;
      controls.maxDistance = reach * 6;
      controls.update();
    } else {
      camera.position.sub(controls.target).multiplyScalar(farther() / before).add(controls.target);
      controls.update();
    }
    draw();
  });
  place.replaceChildren(renderer.domElement);
  resize.observe(place);

  // showLines draws that many layers. Half a layer has half of its lines.
  let shown = ends.length;
  const showLines = (count) => {
    shown = count;
    const whole = Math.floor(count);
    const below = ends[whole - 1] ?? 0;
    mesh.count = Math.round(below + ((ends[whole] ?? below) - below) * (count - whole));
    draw();
  };

  let playing = 0;
  const pause = () => {
    cancelAnimationFrame(playing);
    playing = 0;
  };

  signal.addEventListener("abort", () => {
    pause();
    resize.disconnect();
    controls.dispose();
    for (const part of [mesh, bed, coin, grid]) {
      part.geometry.dispose();
      part.material.dispose();
    }
    mesh.dispose();
    renderer.dispose();
    renderer.forceContextLoss();
    renderer.domElement.remove();
  }, { once: true });

  return {
    layers: ends.length,
    // What stays after the print, in millimetres.
    size: body.isEmpty() ? null : body.getSize(new Vector3()),
    filaments,
    removed,
    showLayers(count) {
      pause();
      showLines(count);
    },
    // play lets the print grow, from the start when it is whole. It tells the layer it is at, and at last that it ended.
    play(tell) {
      const seconds = Math.min(12, Math.max(4, ends.length / 20));
      let count = shown >= ends.length ? 0 : shown;
      let before = performance.now();
      const step = (now) => {
        count = Math.min(ends.length, count + ((now - before) / 1000 / seconds) * ends.length);
        before = now;
        showLines(count);
        playing = count < ends.length ? requestAnimationFrame(step) : 0;
        tell(Math.max(1, Math.floor(count)), playing !== 0);
      };
      playing = requestAnimationFrame(step);
    },
    pause,
    showCoin(on) {
      coin.visible = on;
      // A tiny print would leave the coin outside the picture.
      const far = layBed() * 1.75 * farther();
      const away = camera.position.clone().sub(controls.target);
      if (on && away.length() < far) {
        controls.maxDistance = Math.max(controls.maxDistance, far);
        camera.position.copy(controls.target).add(away.setLength(far));
        controls.update();
      }
      draw();
    },
  };
}
