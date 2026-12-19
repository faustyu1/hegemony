<script setup lang="ts">
import {
  ChevronUp,
  Coins,
  Earth,
  Eye,
  EyeOff,
  Flag,
  Handshake,
  Layers,
  LocateFixed,
  Maximize,
  Minimize,
  Minus,
  Plus,
  Swords,
} from "@lucide/vue";
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from "vue";
import { type Model, type Province, request, type State } from "./api";
import { atlas } from "./atlas";
import { readCamera, saveCamera } from "./camera";

const props = defineProps<{
  state: State;
  current: Province;
  full: boolean;
  compact?: boolean;
}>();
const emit = defineEmits<{ select: [id: number]; expand: [] }>();
const el = ref<HTMLCanvasElement>();
const initialCamera = readCamera(props.state);
const symbols = ref(initialCamera?.symbols ?? true);
type Lens = "politics" | "resources" | "diplomacy" | "army";
const lens = ref<Lens>("politics");
const lensOpen = ref(false);
const lenses: { id: Lens; label: string; icon: typeof Flag }[] = [
  { id: "politics", label: "Политика", icon: Flag },
  { id: "resources", label: "Ресурсы", icon: Coins },
  { id: "diplomacy", label: "Дипломатия", icon: Handshake },
  { id: "army", label: "Армия", icon: Swords },
];
const activeLens = computed(() => lenses.find((l) => l.id === lens.value) ?? lenses[0]);
function pickLens(id: Lens) {
  lens.value = id;
  lensOpen.value = false;
}
const relations = shallowRef<Model["Relations"]>();
async function loadRelations() {
  try {
    relations.value = await request<Model["Relations"]>("/diplomacy");
    redraw();
  } catch {}
}
const diploMaps = computed(() => {
  const myId = props.state.country?.id ?? 0;
  const rel = relations.value;
  const allies = new Set<number>();
  const wars = new Set<number>();
  const friendly = new Set<number>();
  if (myId && rel) {
    for (const a of rel.alliances) {
      if (a.members.includes(myId)) {
        for (const m of a.members) if (m !== myId) allies.add(m);
      }
    }
    for (const p of rel.pacts) {
      if (p.status !== "active" && p.status !== "suspended") continue;
      const other = p.a === myId ? p.b : p.b === myId ? p.a : 0;
      if (!other) continue;
      if (p.kind === "war") wars.add(other);
      else if (p.kind === "nap" || p.kind === "trade_route") friendly.add(other);
    }
  }
  return { myId, allies, wars, friendly };
});
function lensFill(p: Province): string | undefined {
  if (lens.value === "politics") return undefined;
  if (p.ruin) return "#8d9490";
  if (lens.value === "resources") {
    switch (p.modifier) {
      case "grand_hub":
        return "#f5c542";
      case "trade_hub":
        return "#d9922b";
      case "chernozem":
        return "#4fa363";
      case "ore_ridge":
        return "#a86443";
      default:
        return p.terrain === "hills" ? "#9aa39a" : p.terrain === "coast" ? "#cad2c5" : "#b9c2b5";
    }
  }
  if (lens.value === "diplomacy") {
    const { myId, allies, wars, friendly } = diploMaps.value;
    if (!p.ownerId) return "#c3cbbd";
    if (p.ownerId === myId) return "#2f8c6a";
    if (allies.has(p.ownerId)) return "#3b78b5";
    if (wars.has(p.ownerId)) return "#c94a3d";
    if (friendly.has(p.ownerId)) return "#d4a234";
    return "#98a4a6";
  }
  // Army heat map
  if (!p.ownerId) return "#c3cbbd";
  if (p.soldiers === undefined) {
    if (p.intel === "0–2") return "#e4dfc0";
    if (p.intel === "3–5") return "#e0bd72";
    if (p.intel === "6–10") return "#d4844a";
    if (p.intel === "11+") return "#b84339";
    return "#7b8a8f";
  }
  const power = (p.soldiers ?? 0) + (p.tanks ?? 0) * 5 + (p.cruisers ?? 0) * 8 + (p.visiting ?? 0);
  if (power <= 0) return "#dce0d5";
  if (power <= 2) return "#e6dfba";
  if (power <= 5) return "#e2bc6b";
  if (power <= 10) return "#d68245";
  return "#b53f35";
}
let map = atlas(props.state);
let flight = 0,
  fit = 0.25;
let overview = false;
const reduced = matchMedia("(prefers-reduced-motion: reduce)");
function fly(tx: number, ty: number, end: number, wide = false) {
  cancelAnimationFrame(flight);
  overview = wide;
  const sx = x,
    sy = y,
    ss = scale,
    start = performance.now();
  function animate(t: number) {
    const u = reduced.matches ? 1 : Math.min(1, (t - start) / 250);
    const k = 1 - (1 - u) ** 3;
    x = sx + (tx - sx) * k;
    y = sy + (ty - sy) * k;
    scale = ss + (end - ss) * k;
    draw();
    if (u < 1) flight = requestAnimationFrame(animate);
    else persist();
  }
  flight = requestAnimationFrame(animate);
}
function showWorld() {
  fly(map.left + map.width / 2, map.top + map.height / 2, fit, true);
}

let scale = 1,
  base = 1,
  x = 800,
  y = 600,
  w = 0,
  h = 0,
  frame = 0;
let observer: ResizeObserver;
let hover = 0;
let saveTimer = 0;
function persist() {
  if (!w || !h) return;
  saveCamera(props.state, { x, y, scale, overview, symbols: symbols.value, selected: props.current.id });
}
function changed() {
  clearTimeout(saveTimer);
  saveTimer = window.setTimeout(persist, 150);
}
function viewCenterX() {
  if (!props.full && !props.compact && w > 740) {
    const dock = Math.min(400, Math.max(340, w * 0.27)) + 16;
    return Math.max(120, (w - dock) / 2);
  }
  return w / 2;
}
function draw() {
  const canvas = el.value;
  const c = canvas?.getContext("2d");
  if (!c || !canvas || !w || !h) return;
  const cx = viewCenterX();
  c.setTransform(canvas.width / w, 0, 0, canvas.height / h, 0, 0);
  c.clearRect(0, 0, w, h);
  c.save();
  c.translate(cx, h / 2);
  c.scale(scale, scale);
  c.translate(-x, -y);
  const effectiveSymbols = symbols.value || lens.value === "resources";
  map.paint(
    c,
    x + (w / 2 - cx) / scale,
    y,
    scale,
    w,
    h,
    effectiveSymbols,
    lens.value === "politics" ? undefined : lensFill,
  );
  for (const p of props.state.provinces) {
    const cur = props.current.id === p.id;
    const path = map.paths.get(p.id);
    if (path && (p.colony || p.radiation)) {
      c.save();
      c.clip(path);
      const ink = p.radiation
        ? "#583457"
        : (props.state.provinces.find((v) => v.ownerId === p.colony)?.ownerColor ?? "#ab7841");
      c.fillStyle = ink;
      c.globalAlpha = 0.22;
      c.fill(path);
      c.globalAlpha = 0.8;
      c.strokeStyle = ink;
      c.lineWidth = 2 / scale;
      c.beginPath();
      for (let j = -330; j <= 330; j += 10 / scale) {
        c.moveTo(p.center.x + j - 150, p.center.y - 150);
        c.lineTo(p.center.x + j + 150, p.center.y + 150);
      }
      c.stroke();
      c.restore();
    }
    if (path && (cur || hover === p.id)) {
      c.lineJoin = "round";
      c.lineWidth = (cur ? 6.5 : 2.5) / scale;
      c.strokeStyle = cur ? "rgba(255, 248, 224, 0.9)" : "rgba(255, 255, 255, 0.65)";
      c.stroke(path);
      c.fillStyle = p.ruin
        ? "#192d3514"
        : cur
          ? "rgba(255, 243, 194, 0.34)"
          : "rgba(255, 250, 228, 0.24)";
      c.fill(path);
      c.lineWidth = (cur ? 2.6 : 1.2) / scale;
      c.strokeStyle = cur ? "#c99636" : "#263c44";
      c.stroke(path);
    }
  }
  if (symbols.value && scale > 0.44)
    for (const edge of props.state.borders) {
      if (!edge.bridge) continue;
      const middle = map.crossings.get(`${edge.a}/${edge.b}`);
      if (!middle) continue;
      const a = props.state.provinces[edge.a - 1].center,
        b = props.state.provinces[edge.b - 1].center;
      c.save();
      c.translate(middle.x, middle.y);
      c.rotate(Math.atan2(b.y - a.y, b.x - a.x));
      c.scale(1 / scale, 1 / scale);
      c.strokeStyle = "#513820";
      c.lineWidth = 1.6;
      c.fillStyle = "#eac489";
      c.fillRect(-10, -4, 20, 8);
      c.strokeRect(-10, -4, 20, 8);
      for (let j = -6; j <= 6; j += 4) c.fillRect(j, -5, 1, 10);
      c.restore();
    }
  c.restore();
  for (const p of props.state.provinces) {
    const selected = p.id === props.current.id;
    if (!selected && !symbols.value) continue;
    if (!selected && !p.capital && !p.ruin && scale < 1.6 && (!(p.ownerId || p.colony) || scale < 0.76))
      continue;
    const px = (p.center.x - x) * scale + cx,
      py = (p.center.y - y) * scale + h / 2;
    if (px < -120 || px > w + 120 || py < -60 || py > h + 60) continue;
    c.textAlign = "center";
    c.textBaseline = "middle";
    if (!selected && scale < 0.45) {
      c.fillStyle = p.ruin ? "#556163" : (p.ownerColor ?? "#ffe68c");
      c.strokeStyle = "#fff6ce";
      c.lineWidth = 2;
      c.beginPath();
      c.arc(px, py, 4, 0, 7);
      c.fill();
      c.stroke();
      continue;
    }
    if (p.ruin) {
      c.save();
      c.translate(px, py);
      const size = selected ? 1.28 : Math.min(1, scale);
      c.scale(size, size);
      c.lineJoin = "round";
      c.lineWidth = 1.6;
      c.fillStyle = "#efe1bd";
      c.strokeStyle = "#263b40";
      const tower = new Path2D("M-12 10V-6h3v3h3v-4h3V2L1 5 4 2V-2H8V1H12V10Z");
      c.fill(tower);
      c.stroke(tower);
      c.fillStyle = "#263b40";
      c.fillRect(-8, -15, 1.6, 10);
      c.fillRect(-9, 0, 2, 4);
      c.fillRect(6, 5, 3, 5);
      const banner = new Path2D("M-7 -15L7 -14 2 -11 6 -8 -7 -9Z");
      c.fillStyle = p.ruin.color;
      c.fill(banner);
      c.stroke(banner);
      c.restore();
    } else if (selected || p.capital) {
      c.fillStyle = selected ? "#172e39" : "#f8f4ea";
      c.strokeStyle = selected ? "#e3ba61" : "#2b424a";
      c.lineWidth = 1.6;
      c.beginPath();
      c.arc(px, py, 11, 0, 7);
      c.fill();
      c.stroke();
      c.fillStyle = selected ? "#f4cc6c" : "#18303b";
      c.font = "14px Georgia";
      c.fillText(p.capital ? "♛" : "✦", px, py + 0.5);
    }
    c.font = `${selected ? "600 13.5px" : "500 11px"} "Golos Text Variable",sans-serif`;
    const label = p.ruin ? `Руины · ${p.ruin.name}` : (p.ownerName ?? p.name);
    if (symbols.value && (p.soldiers !== undefined || p.intel) && scale >= 0.78) {
      const badge =
        p.intel ?? String((p.soldiers ?? 0) + (p.tanks ?? 0) + (p.cruisers ?? 0) + (p.visiting ?? 0));
      const offset = selected || p.capital ? 22 : 0;
      const len = Math.max(22, 10 + badge.length * 7);
      c.save();
      c.fillStyle = "#f9f6ee";
      c.strokeStyle = "rgba(25, 45, 53, 0.36)";
      c.lineWidth = 1;
      c.beginPath();
      c.roundRect(px - len / 2, py + offset - 8, len, 16, 8);
      c.fill();
      c.stroke();
      c.fillStyle = "#18303b";
      c.font = '600 11px "Golos Text Variable"';
      c.fillText(badge, px, py + offset + 0.5);
      c.restore();
    }
    if (symbols.value && p.port && scale >= 0.95) {
      c.save();
      c.translate(px - 24, py);
      c.fillStyle = "#113c49";
      c.strokeStyle = "#fff3cd";
      c.lineWidth = 1.5;
      c.beginPath();
      c.arc(0, 0, 9, 0, 2 * Math.PI);
      c.fill();
      c.beginPath();
      c.arc(0, -4, 1.6, 0, 2 * Math.PI);
      c.moveTo(0, -2);
      c.lineTo(0, 5);
      c.moveTo(-3, -1);
      c.lineTo(3, -1);
      c.moveTo(-5, 1);
      c.quadraticCurveTo(0, 9, 5, 1);
      c.stroke();
      c.restore();
    }
    if (symbols.value && p.buildings?.includes("air_defense") && scale >= 0.8) {
      c.save();
      c.fillStyle = "#163c41";
      c.beginPath();
      c.roundRect(px + 14, py - 8, 28, 16, 5);
      c.fill();
      c.fillStyle = "#f8f6df";
      c.font = '600 10px "Golos Text Variable"';
      c.fillText("ПВО", px + 28, py);
      c.restore();
    }
    if (!selected && !p.capital && scale < 1.6) continue;
    const width = Math.min(168, c.measureText(label).width + 18);
    const ly = py + (selected && p.ruin ? -40 : selected || p.capital ? -30 : 34);
    if (selected || p.capital) {
      c.save();
      c.fillStyle = selected ? "#18303b" : "rgba(249, 246, 238, 0.94)";
      c.strokeStyle = selected ? "#18303b" : "rgba(24, 48, 59, 0.24)";
      c.lineWidth = 1;
      c.beginPath();
      c.roundRect(px - width / 2, ly - 12, width, 24, 12);
      c.fill();
      c.stroke();
      c.fillStyle = selected ? "#f9f6ee" : "#18303b";
      c.fillText(label, px, ly + 0.5, width - 14);
      c.restore();
    } else {
      c.strokeStyle = "rgba(249, 246, 238, 0.92)";
      c.lineWidth = 3;
      c.strokeText(label, px, ly);
      c.fillStyle = "#1c333c";
      c.fillText(label, px, ly, width - 12);
    }
  }
}
function redraw() {
  cancelAnimationFrame(frame);
  frame = requestAnimationFrame(draw);
}
function zoom(amount: number, px = viewCenterX(), py = h / 2) {
  cancelAnimationFrame(flight);
  overview = false;
  const cx = viewCenterX();
  const next = Math.max(fit * 0.8, Math.min(3.2, scale * amount));
  x += (px - cx) * (1 / scale - 1 / next);
  y += (py - h / 2) * (1 / scale - 1 / next);
  x = Math.max(map.left, Math.min(map.left + map.width, x));
  y = Math.max(map.top, Math.min(map.top + map.height, y));
  scale = next;
  changed();
  redraw();
}
function center() {
  fly(props.current.center.x, props.current.center.y, base);
}
function resize() {
  const a = el.value;
  if (!a) return;
  const initial = !w;
  const nextClientW = a.clientWidth;
  const nextClientH = a.clientHeight;
  if (!nextClientW || !nextClientH) return;
  w = nextClientW;
  h = nextClientH;
  const ratio = Math.min(2, window.devicePixelRatio || 1, Math.sqrt(12000000 / (w * h)));
  const nextW = Math.round(w * ratio);
  const nextH = Math.round(h * ratio);
  if (a.width !== nextW || a.height !== nextH) {
    a.width = nextW;
    a.height = nextH;
  }
  base = Math.max(0.68, Math.min(w / 1260, h / 900));
  const availW =
    !props.full && !props.compact && w > 740
      ? Math.max(240, w - Math.min(400, Math.max(340, w * 0.27)) - 32)
      : w;
  fit = Math.min(availW / map.width, h / map.height) * 0.92;
  if (initial) {
    x = props.current.center.x;
    y = props.current.center.y;
    scale = base;
    if (initialCamera) {
      x = Math.max(map.left, Math.min(map.left + map.width, initialCamera.x));
      y = Math.max(map.top, Math.min(map.top + map.height, initialCamera.y));
      overview = initialCamera.overview;
      scale = Math.max(fit * 0.8, Math.min(3.2, initialCamera.scale));
    }
  }
  if (overview) scale = fit;
  draw();
}
const points = new Map<number, { x: number; y: number }>();
let moved = 0;
function down(e: PointerEvent) {
  lensOpen.value = false;
  cancelAnimationFrame(flight);
  el.value?.setPointerCapture(e.pointerId);
  points.set(e.pointerId, { x: e.offsetX, y: e.offsetY });
  moved = points.size > 1 ? 10 : 0;
}
function hit(px: number, py: number) {
  const ctx = el.value?.getContext("2d");
  if (!ctx) return 0;
  ctx.save();
  ctx.resetTransform();
  let id = 0;
  const wx = x + (px - viewCenterX()) / scale,
    wy = y + (py - h / 2) / scale;
  for (const [key, path] of map.paths) {
    const p = props.state.provinces[key - 1];
    if (Math.abs(wx - p.center.x) > 140 || Math.abs(wy - p.center.y) > 140) continue;
    if (ctx.isPointInPath(path, wx, wy)) {
      id = key;
      break;
    }
  }
  ctx.restore();
  return id;
}
function move(e: PointerEvent) {
  const p = points.get(e.pointerId);
  const px = e.offsetX,
    py = e.offsetY;
  if (!p) {
    const id = hit(px, py);
    if (hover !== id) {
      hover = id;
      redraw();
    }
    return;
  }
  const dx = px - p.x,
    dy = py - p.y;
  moved += Math.hypot(dx, dy);
  overview = false;
  changed();
  if (points.size === 1) {
    x = Math.max(map.left, Math.min(map.left + map.width, x - dx / scale));
    y = Math.max(map.top, Math.min(map.top + map.height, y - dy / scale));
  } else {
    const q = [...points.values()].find((z) => z !== p);
    if (q)
      zoom(
        Math.hypot(px - q.x, py - q.y) / Math.max(1, Math.hypot(p.x - q.x, p.y - q.y)),
        (px + q.x) / 2,
        (py + q.y) / 2,
      );
  }
  points.set(e.pointerId, { x: px, y: py });
  redraw();
}
function up(e: PointerEvent) {
  points.delete(e.pointerId);
  if (moved > 5 || e.type === "pointercancel") return;
  const id = hit(e.offsetX, e.offsetY);
  if (id === props.current.id) center();
  else if (id) emit("select", id);
}
watch(
  () => props.state,
  () => {
    redraw();
    if (lens.value === "diplomacy") loadRelations();
  },
);
watch(lens, (v) => {
  if (v === "diplomacy") loadRelations();
  redraw();
});
watch(
  () => [props.full, props.compact],
  () => {
    resize();
    redraw();
  },
);
watch(symbols, () => {
  persist();
  redraw();
});
watch(
  () => props.state.provinces.map((p) => p.ruin?.formerId ?? p.ownerColor ?? "-").join(","),
  () => {
    map = atlas(props.state);
    redraw();
  },
);
watch(
  () => props.current.id,
  () => {
    fly(props.current.center.x, props.current.center.y, Math.max(scale, base));
  },
);
onMounted(() => {
  window.addEventListener("pagehide", persist);
  observer = new ResizeObserver(resize);
  if (el.value) observer.observe(el.value);
  document.fonts.ready.then(redraw);
});
onUnmounted(() => {
  cancelAnimationFrame(flight);
  clearTimeout(saveTimer);
  window.removeEventListener("pagehide", persist);
  observer.disconnect();
  cancelAnimationFrame(frame);
});
</script>
<template>
  <section class="sea">
    <canvas
      ref="el"
      aria-label="Карта провинций"
      @pointerdown="down"
      @pointermove="move"
      @pointerup="up"
      @pointercancel="up"
      @pointerleave="
        hover = 0;
        redraw();
      "
      @wheel.prevent="zoom(Math.exp(-$event.deltaY * 0.0015), $event.offsetX, $event.offsetY)"
    />
    <div class="layers">
      <button type="button" aria-label="Весь мир" title="Весь мир" @click="showWorld">
        <Earth /><span>Весь мир</span>
      </button>
      <button
        type="button"
        :aria-pressed="symbols"
        aria-label="Обозначения"
        title="Обозначения"
        @click="symbols = !symbols"
      >
        <Eye v-if="symbols" /><EyeOff v-else />
      </button>
    </div>
    <div class="lens-wrap">
      <div class="lens-anchor">
        <div v-if="lensOpen" class="lens-menu">
          <button
            v-for="l in lenses"
            :key="l.id"
            type="button"
            :class="{ active: lens === l.id }"
            :aria-pressed="lens === l.id"
            @click="pickLens(l.id)"
          >
            <component :is="l.icon" :size="15" />
            <span>{{ l.label }}</span>
          </button>
        </div>
        <button
          type="button"
          class="lens-trigger"
          :class="{ open: lensOpen, tinted: lens !== 'politics' }"
          :aria-expanded="lensOpen"
          aria-label="Слои карты"
          title="Слои карты"
          @click="lensOpen = !lensOpen"
        >
          <component :is="lens === 'politics' ? Layers : activeLens.icon" :size="15" />
          <span>{{ lens === "politics" ? "Слои" : activeLens.label }}</span>
          <ChevronUp :size="14" class="lens-chev" />
        </button>
      </div>
      <div v-if="lens === 'resources'" class="lens-legend">
        <span><i aria-hidden="true" style="background: #f5c542;" />Великий узел</span>
        <span><i aria-hidden="true" style="background: #d9922b;" />Торговый</span>
        <span><i aria-hidden="true" style="background: #4fa363;" />Чернозём</span>
        <span><i aria-hidden="true" style="background: #a86443;" />Руда</span>
      </div>
      <div v-else-if="lens === 'diplomacy'" class="lens-legend">
        <span><i aria-hidden="true" style="background: #2f8c6a;" />Вы</span>
        <span><i aria-hidden="true" style="background: #3b78b5;" />Альянс</span>
        <span><i aria-hidden="true" style="background: #d4a234;" />Пакт</span>
        <span><i aria-hidden="true" style="background: #c94a3d;" />Война</span>
      </div>
      <div v-else-if="lens === 'army'" class="lens-legend">
        <span><i aria-hidden="true" style="background: #e6dfba;" />1–2</span>
        <span><i aria-hidden="true" style="background: #e2bc6b;" />3–5</span>
        <span><i aria-hidden="true" style="background: #d68245;" />6–10</span>
        <span><i aria-hidden="true" style="background: #b53f35;" />11+</span>
        <span><i aria-hidden="true" style="background: #7b8a8f;" />?</span>
      </div>
    </div>
    <div class="tools">
      <button type="button" aria-label="Приблизить" @click="fly(x, y, Math.min(3.2, scale * 1.35))">
        <Plus />
      </button><button
        type="button"
        aria-label="Отдалить"
        @click="fly(x, y, Math.max(fit, scale / 1.35))"
      >
        <Minus />
      </button><button type="button" aria-label="К выбранной провинции" @click="center">
        <LocateFixed />
      </button>
    </div>
    <button
      type="button"
      class="expand"
      :aria-label="full ? 'Показать панель' : 'Только карта'"
      @click="emit('expand')"
    >
      <Minimize v-if="full" /><Maximize v-else />
    </button>
  </section>
</template>
