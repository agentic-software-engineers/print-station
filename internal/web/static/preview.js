// The view of a print in 3D, made of the lines the printer will lay down.

import {
  Box3, BoxGeometry, DirectionalLight, HemisphereLight, InstancedMesh, Matrix4, Mesh, MeshLambertMaterial, OrbitControls,
  PerspectiveCamera, PlaneGeometry, Quaternion, Scene, Vector3, WebGLRenderer,
} from "./lib/three.js";

const PARTS = 8;

function load(path, signal) {
  return new Promise((done, fail) => {
    const worker = new Worker(new URL("gcode.js", import.meta.url), { type: "module" });
    const end = (model) => {
      worker.terminate();
      if (model && !signal.aborted) done(model);
      else fail(new Error("preview"));
    };
    worker.onmessage = ({ data }) => end(data);
    worker.onerror = () => end();
    signal.addEventListener("abort", () => end());
    worker.postMessage(new URL(path, document.baseURI).href);
  });
}

// build makes one long box for every line, all in one object.
function build(lines) {
  const count = lines.length / PARTS;
  const mesh = new InstancedMesh(new BoxGeometry(), new MeshLambertMaterial({ color: 0x27bbe5 }), count);
  const box = new Box3();
  const [from, to, way, scale] = [new Vector3(), new Vector3(), new Vector3(), new Vector3()];
  const [turn, matrix, ahead] = [new Quaternion(), new Matrix4(), new Vector3(1, 0, 0)];
  for (let i = 0; i < count; i++) {
    const at = i * PARTS;
    from.fromArray(lines, at);
    to.fromArray(lines, at + 3);
    box.expandByPoint(from).expandByPoint(to);
    way.subVectors(to, from);
    const length = way.length();
    turn.setFromUnitVectors(ahead, way.normalize());
    // A line is a bit longer than its way, so corners close.
    scale.set(length + lines[at + 6] / 2, lines[at + 6], lines[at + 7]);
    from.add(to).multiplyScalar(0.5);
    from.z -= lines[at + 7] / 2;
    mesh.setMatrixAt(i, matrix.compose(from, turn, scale));
  }
  mesh.frustumCulled = false;
  return { mesh, box };
}

// openPreview draws the print at a path into a box of the page. It ends with the signal.
export async function openPreview(place, path, signal) {
  const { lines, ends } = await load(path, signal);
  const { mesh, box } = build(lines);
  const renderer = new WebGLRenderer({ antialias: true, alpha: true });
  renderer.setPixelRatio(Math.min(devicePixelRatio, 2));
  const scene = new Scene();
  const sun = new DirectionalLight(0xffffff, 2.2);
  sun.position.set(-1, -2, 3);
  scene.add(mesh, sun, new HemisphereLight(0xffffff, 0x24505e, 1.8));

  const size = box.getSize(new Vector3());
  const middle = box.getCenter(new Vector3());
  const reach = Math.max(size.length(), 10);
  const bed = new Mesh(new PlaneGeometry(size.x + 24, size.y + 24), new MeshLambertMaterial({ color: 0x56636a, transparent: true, opacity: 0.35 }));
  bed.position.set(middle.x, middle.y, -0.05);
  scene.add(bed);

  const camera = new PerspectiveCamera(35, 1, reach / 100, reach * 20);
  camera.up.set(0, 0, 1);
  const controls = new OrbitControls(camera, renderer.domElement);
  controls.target.copy(middle);
  controls.maxPolarAngle = Math.PI / 2;
  controls.enablePan = false;

  const draw = () => renderer.render(scene, camera);
  controls.addEventListener("change", draw);
  let placed = false;
  const resize = new ResizeObserver(() => {
    const { clientWidth: width, clientHeight: height } = place;
    if (!width || !height) return;
    renderer.setSize(width, height);
    camera.aspect = width / height;
    camera.updateProjectionMatrix();
    if (!placed) {
      placed = true;
      camera.position.copy(middle).addScaledVector(new Vector3(-0.55, -1, 0.7).normalize(), (reach * 1.75) / Math.min(1, camera.aspect));
      controls.minDistance = reach / 4;
      controls.maxDistance = reach * 6;
      controls.update();
    }
    draw();
  });
  place.replaceChildren(renderer.domElement);
  resize.observe(place);

  signal.addEventListener("abort", () => {
    resize.disconnect();
    controls.dispose();
    for (const part of [mesh, bed]) {
      part.geometry.dispose();
      part.material.dispose();
    }
    mesh.dispose();
    renderer.dispose();
    renderer.forceContextLoss();
    renderer.domElement.remove();
  });

  return {
    layers: ends.length,
    showLayers(count) {
      mesh.count = ends[count - 1];
      draw();
    },
  };
}
