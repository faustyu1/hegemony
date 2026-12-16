import type { State } from "./api";

export type Camera = {
  x: number;
  y: number;
  scale: number;
  overview: boolean;
  symbols: boolean;
  selected: number;
};
function key(state: State) {
  return `hegemony:camera:v1:${state.provinces.length}:${state.country?.id ?? "observer"}`;
}
export function readCamera(state: State): Camera | undefined {
  try {
    const camera = JSON.parse(localStorage.getItem(key(state)) ?? "null");
    if (
      camera &&
      [camera.x, camera.y, camera.scale].every(Number.isFinite) &&
      camera.scale > 0 &&
      typeof camera.overview === "boolean" &&
      typeof camera.symbols === "boolean" &&
      state.provinces.some((p) => p.id === camera.selected)
    )
      return camera;
  } catch {
    /* Storage may be disabled in an embedded browser. */
  }
}
export function saveCamera(state: State, camera: Camera) {
  try {
    localStorage.setItem(key(state), JSON.stringify(camera));
  } catch {
    /* Keep the map usable without storage. */
  }
}
