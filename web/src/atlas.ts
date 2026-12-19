import type { Model, Province, State } from "./api";

type Point = Model["Point"];
type Pen = CanvasRenderingContext2D;
const key = (a: Point, b: Point) => [`${a.x},${a.y}`, `${b.x},${b.y}`].sort().join("/");
function random(seed: number) {
  let x = seed + 7327;
  return () => {
    x = (Math.imul(x, 1664525) + 1013904223) >>> 0;
    return x / 4294967296;
  };
}
// Both sides of a border share the same points, including at high zoom.
function edge(a: Point, b: Point, coast: boolean): Point[] {
  if (a.x > b.x || (a.x === b.x && a.y > b.y)) return edge(b, a, coast).reverse();
  const rng = random(Math.round(a.x * 112 + b.y * 730));
  const points = [a];
  function split(p: Point, q: Point, n: number) {
    if (n === 0) {
      points.push(q);
      return;
    }
    const jitter = (rng() - 0.5) * (coast ? 0.56 : 0.13);
    const m = { x: (p.x + q.x) / 2 + (p.y - q.y) * jitter, y: (p.y + q.y) / 2 + (q.x - p.x) * jitter };
    split(p, m, n - 1);
    split(m, q, n - 1);
  }
  split(a, b, coast ? 5 : 3);
  return points;
}
function line(ctx: Pen, points: number[], fill: string, stroke?: string) {
  ctx.beginPath();
  ctx.moveTo(points[0], points[1]);
  for (let i = 2; i < points.length; i += 2) ctx.lineTo(points[i], points[i + 1]);
  ctx.closePath();
  ctx.fillStyle = fill;
  ctx.fill();
  if (stroke) {
    ctx.strokeStyle = stroke;
    ctx.lineWidth = 0.85;
    ctx.stroke();
  }
}
function mountain(c: Pen, x: number, y: number, r: number) {
  c.save();
  c.translate(x, y);
  c.scale(r, r);
  line(c, [-14, 6, -5, -7, 0, -15, 6, -4, 14, 6, 6, 4, 0, 6, -5, 4], "#dfd2ab", "#595f50");
  line(c, [0, -14, 5, -4, 13, 5, 5, 3, 1, 5, 2, -1, -1, 0], "#777f69");
  line(c, [-6, -5, 0, -14, 6, -4, 2, -6, 0, -4, -1, -7], "#fff4d8");
  c.restore();
}
function tree(c: Pen, x: number, y: number, r: number) {
  c.save();
  c.translate(x, y);
  c.scale(r, r);
  c.fillStyle = "#42634e";
  c.fillRect(-0.65, 0, 1.3, 4);
  line(c, [-4, 2, -2, -2, -3, -2, 0, -9, 3, -2, 2, -2, 4, 2], "#528260", "#365d4d");
  line(c, [0, -8, 2, -3, 1, -3, 3, 1, 0, 1], "#315c4d");
  c.restore();
}
function drawTerrain(c: Pen, p: Province, scale: number) {
  const rng = random(p.id * 921);
  c.save();
  c.translate(p.center.x, p.center.y);
  if (scale >= 1.1) {
    const grain = random(p.id * 862);
    c.fillStyle = "#fffbd833";
    c.beginPath();
    for (let i = 0; i < 36; i++) {
      const x = grain() * 140 - 70,
        y = grain() * 140 - 70;
      c.moveTo(x + 1.35, y);
      c.ellipse(x, y, 1.35, 0.42, 0, 0, Math.PI * 2);
    }
    c.fill();
  }
  const size = Math.min(1, 1.7 / scale);
  c.scale(size, size);
  if (p.terrain === "hills" || p.modifier === "ore_ridge") {
    mountain(c, -12, 4, 0.83);
    mountain(c, 1, 0, 1.16);
    mountain(c, 14, 6, 0.72);
  } else if (p.modifier === "grand_hub") {
    // 8-point gilded citadel star for strategic Grand Hub provinces
    c.beginPath();
    for (let i = 0; i < 16; i++) {
      const ang = (i * Math.PI) / 8 - Math.PI / 2;
      const rad = i % 2 === 0 ? 15 : 6.5;
      const px = Math.cos(ang) * rad;
      const py = Math.sin(ang) * rad;
      if (i === 0) c.moveTo(px, py);
      else c.lineTo(px, py);
    }
    c.closePath();
    c.fillStyle = "#ffe07d";
    c.fill();
    c.strokeStyle = "#5c3b14";
    c.lineWidth = 1.4;
    c.stroke();
    c.beginPath();
    c.arc(0, 0, 4.2, 0, Math.PI * 2);
    c.fillStyle = "#b8741e";
    c.fill();
  } else if (p.modifier === "trade_hub") {
    line(c, [-11, 5, 0, -12, 11, 5], "#f4c968", "#664727");
    line(c, [-11, 5, 11, 5, 0, 11], "#b9873c", "#664727");
  } else if (p.modifier === "chernozem") {
    c.strokeStyle = "#98742f";
    c.lineWidth = 1.5;
    for (let j = -1; j < 2; j++) {
      c.save();
      c.translate(0, 10);
      c.rotate(j * 0.45);
      c.beginPath();
      c.moveTo(0, 0);
      c.lineTo(0, -19);
      c.stroke();
      for (let i = 0; i < 4; i++) {
        for (const s of [-1, 1]) {
          c.beginPath();
          c.ellipse(s * 1.6, -10 - i * 3, 1.55, 3, -s * 0.65, 0, 7);
          c.fillStyle = "#fff0a0";
          c.stroke();
          c.fill();
        }
      }
      c.restore();
    }
  } else if (rng() < 0.72) {
    const x = rng() * 26 - 13,
      y = rng() * 9 - 6;
    for (let j = 0; j < 3; j++)
      for (let i = 0; i < j + 2; i++)
        tree(c, x + (i - (j + 1) * 0.5) * 7 + rng() * 2, y + j * 6 - 7, rng() * 0.5 + 0.65);
  }
  c.restore();
}
export function atlas(state: State) {
  const vertices = state.provinces.flatMap((p) => p.polygon);
  const xs = vertices.map((v) => v.x),
    ys = vertices.map((v) => v.y);
  const left = Math.floor(Math.min(...xs)) - 35,
    top = Math.floor(Math.min(...ys)) - 35;
  const width = Math.ceil(Math.max(...xs)) - left + 35,
    height = Math.ceil(Math.max(...ys)) - top + 35;
  const adjacent = new Map<string, number[]>();
  for (const p of state.provinces)
    p.polygon.forEach((v, i) => {
      const k = key(v, p.polygon[(i + 1) % p.polygon.length]);
      adjacent.set(k, [...(adjacent.get(k) ?? []), p.id]);
    });
  const rivers = new Set(state.borders.filter((b) => b.river).map((b) => `${b.a}/${b.b}`));
  const paths = new Map<number, Path2D>();
  const crossings = new Map<string, Point>();
  const frontiers = new Path2D(),
    water = new Path2D(),
    shore = new Path2D();
  const regions: { p: Province; path: Path2D; radius: number }[] = [];
  for (const p of state.provinces) {
    const path = new Path2D();
    let radius = 0;
    path.moveTo(p.polygon[0].x, p.polygon[0].y);
    p.polygon.forEach((a, i) => {
      const b = p.polygon[(i + 1) % p.polygon.length];
      const pair = adjacent.get(key(a, b)) ?? [];
      const river = pair[0] === p.id && rivers.has(pair.join("/"));
      const frontier =
        (pair.length === 1 && p.ownerId !== undefined) ||
        (pair.length === 2 && pair[0] === p.id && state.provinces[pair[1] - 1].ownerId !== p.ownerId);
      if (frontier) frontiers.moveTo(a.x, a.y);
      if (pair.length === 1) shore.moveTo(a.x, a.y);
      if (river) {
        water.moveTo(a.x, a.y);
        const points = edge(a, b, false);
        crossings.set(pair.join("/"), points[Math.floor(points.length / 2)]);
      }
      for (const v of edge(a, b, pair.length === 1)) {
        path.lineTo(v.x, v.y);
        if (frontier) frontiers.lineTo(v.x, v.y);
        if (pair.length === 1) shore.lineTo(v.x, v.y);
        radius = Math.max(radius, Math.abs(v.x - p.center.x), Math.abs(v.y - p.center.y));
        if (river) water.lineTo(v.x, v.y);
      }
    });
    path.closePath();
    paths.set(p.id, path);
    regions.push({ p, path, radius });
  }
  const tones = ["#efe7d1", "#ebe2ca", "#f3ecd8", "#e8dfc7", "#ede5ce"];
  function paint(
    c: Pen,
    x: number,
    y: number,
    scale: number,
    w: number,
    h: number,
    symbols: boolean,
    fillOf?: (p: Province) => string | undefined,
  ) {
    const detail = symbols ? Math.min(1, Math.max(0, (scale - 0.5) / 0.28)) : 0;
    c.lineJoin = "round";
    c.lineCap = "round";
    for (const [weight, color] of [
      [34, "rgba(104, 152, 166, 0.14)"],
      [18, "rgba(255, 255, 255, 0.34)"],
      [8, "rgba(255, 255, 255, 0.52)"],
      [3.6, "#31474f"],
      [1.8, "#f7f1e1"],
    ] as const) {
      c.lineWidth = weight;
      c.strokeStyle = color;
      c.stroke(shore);
    }
    const visible = regions.filter(
      ({ p, radius }) =>
        Math.abs(p.center.x - x) < w / (2 * scale) + radius + 5 &&
        Math.abs(p.center.y - y) < h / (2 * scale) + radius + 5,
    );
    for (const { p, path } of visible) {
      const custom = fillOf?.(p);
      c.fillStyle =
        custom ??
        (p.ruin
          ? "#cbc5ba"
          : (p.ownerColor ??
            (p.modifier === "grand_hub"
              ? "#f0d993"
              : p.terrain === "hills"
                ? "#e0d5b8"
                : p.modifier === "chernozem"
                  ? "#e4dfaf"
                  : tones[p.id % tones.length])));
      c.fill(path);
      c.strokeStyle = "rgba(42, 58, 64, 0.34)";
      c.lineWidth = Math.min(1.4, 1.8 / scale);
      c.stroke(path);
      if (!p.ruin && detail > 0) {
        c.save();
        c.clip(path);
        c.globalAlpha = detail * 0.92;
        drawTerrain(c, p, scale);
        c.restore();
      }
    }
    c.lineJoin = "round";
    c.lineCap = "round";
    c.strokeStyle = "#263c44";
    c.lineWidth = Math.max(2.2 / scale, Math.min(4.2, 6 / scale));
    c.stroke(frontiers);
    c.strokeStyle = "#5c9eb3";
    c.lineWidth = Math.min(3.6, 5.5 / scale);
    c.stroke(water);
    c.lineWidth = Math.min(1.6, 3.2 / scale);
    c.strokeStyle = "#9ad0df";
    c.stroke(water);
  }
  return { paint, paths, left, top, width, height, crossings };
}
