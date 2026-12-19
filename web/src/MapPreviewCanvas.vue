<script setup lang="ts">
import { LocateFixed, Minus, Plus } from "@lucide/vue";
import { onMounted, onUnmounted, ref, watch } from "vue";
import type { WaterMode, WorldMap } from "./api";

const props = defineProps<{
  map?: WorldMap;
  waterMode?: WaterMode;
  loading?: boolean;
  hideOverlay?: boolean;
}>();

const el = ref<HTMLCanvasElement>();
let w = 0;
let h = 0;
let scale = 1;
let fitScale = 1;
let cx = 0;
let cy = 0;
let minX = 0;
let maxX = 1600;
let minY = 0;
let maxY = 1200;
let observer: ResizeObserver | undefined;
let dragging = false;
let lastX = 0;
let lastY = 0;
let rafId = 0;

function scheduleDraw() {
  if (rafId) cancelAnimationFrame(rafId);
  rafId = requestAnimationFrame(() => {
    rafId = 0;
    draw();
  });
}

function computeBounds(resetCamera = true) {
  const m = props.map;
  if (!m?.provinces.length) return;
  minX = Infinity;
  minY = Infinity;
  maxX = -Infinity;
  maxY = -Infinity;
  for (const p of m.provinces) {
    for (const pt of p.polygon) {
      if (pt.x < minX) minX = pt.x;
      if (pt.y < minY) minY = pt.y;
      if (pt.x > maxX) maxX = pt.x;
      if (pt.y > maxY) maxY = pt.y;
    }
  }
  const pad = 64;
  minX -= pad;
  minY -= pad;
  maxX += pad;
  maxY += pad;
  if (w > 0 && h > 0) {
    const prevFit = fitScale;
    const legendReserve = props.hideOverlay ? 0 : 48;
    const availW = Math.max(80, w - 36);
    const availH = Math.max(80, h - legendReserve - 24);
    fitScale = Math.min(availW / Math.max(1, maxX - minX), availH / Math.max(1, maxY - minY));
    if (resetCamera || !prevFit) {
      scale = fitScale;
      cx = (minX + maxX) / 2;
      cy = (minY + maxY) / 2 + (props.hideOverlay ? 0 : legendReserve / 2 / Math.max(0.01, scale));
    }
  }
}

function draw() {
  const canvas = el.value;
  const ctx = canvas?.getContext("2d");
  if (!canvas || !ctx || !w || !h) return;
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);

  // Ocean or parchment backdrop
  ctx.fillStyle = props.waterMode === "landlocked" ? "#dfd8c5" : "#c4dde3";
  ctx.fillRect(0, 0, w, h);

  const m = props.map;
  if (!m || !m.provinces.length) return;

  ctx.save();
  ctx.translate(w / 2, h / 2);
  ctx.scale(scale, scale);
  ctx.translate(-cx, -cy);

  // Subtle sea grid lines
  if (props.waterMode !== "landlocked") {
    ctx.strokeStyle = "rgba(24, 48, 59, 0.06)";
    ctx.lineWidth = 1 / scale;
    const step = 160;
    const startX = Math.floor((minX - 400) / step) * step;
    const endX = Math.ceil((maxX + 400) / step) * step;
    const startY = Math.floor((minY - 400) / step) * step;
    const endY = Math.ceil((maxY + 400) / step) * step;
    ctx.beginPath();
    for (let x = startX; x <= endX; x += step) {
      ctx.moveTo(x, startY);
      ctx.lineTo(x, endY);
    }
    for (let y = startY; y <= endY; y += step) {
      ctx.moveTo(startX, y);
      ctx.lineTo(endX, y);
    }
    ctx.stroke();
  }

  // Soft coastal shadow
  if (props.waterMode !== "landlocked") {
    ctx.fillStyle = "rgba(24, 48, 59, 0.14)";
    for (const p of m.provinces) {
      if (p.polygon.length < 3) continue;
      ctx.beginPath();
      ctx.moveTo(p.polygon[0].x + 5, p.polygon[0].y + 7);
      for (let i = 1; i < p.polygon.length; i++) {
        ctx.lineTo(p.polygon[i].x + 5, p.polygon[i].y + 7);
      }
      ctx.closePath();
      ctx.fill();
    }
  }

  const byId = new Map(m.provinces.map((p) => [p.id, p]));

  // Provinces fill + borders
  for (const p of m.provinces) {
    if (p.polygon.length < 3) continue;
    ctx.beginPath();
    ctx.moveTo(p.polygon[0].x, p.polygon[0].y);
    for (let i = 1; i < p.polygon.length; i++) {
      ctx.lineTo(p.polygon[i].x, p.polygon[i].y);
    }
    ctx.closePath();

    if (p.terrain === "hills") {
      ctx.fillStyle = "#dfd4b8";
    } else if (p.terrain === "coast") {
      ctx.fillStyle = "#f4eedc";
    } else {
      ctx.fillStyle = "#eee6d1";
    }
    ctx.fill();
    ctx.strokeStyle = "rgba(38, 56, 64, 0.32)";
    ctx.lineWidth = Math.max(0.9, 1.2 / scale);
    ctx.stroke();

    // Special modifier indicator
    if (p.modifier && p.modifier !== "none") {
      if (p.modifier === "grand_hub") {
        const r = Math.max(6, 8.5 / Math.sqrt(scale));
        ctx.beginPath();
        for (let i = 0; i < 8; i++) {
          const ang = (i * Math.PI) / 4 - Math.PI / 2;
          const rad = i % 2 === 0 ? r : r * 0.45;
          const px = p.center.x + Math.cos(ang) * rad;
          const py = p.center.y + Math.sin(ang) * rad;
          if (i === 0) ctx.moveTo(px, py);
          else ctx.lineTo(px, py);
        }
        ctx.closePath();
        ctx.fillStyle = "#f4c042";
        ctx.fill();
        ctx.strokeStyle = "#4d2f0c";
        ctx.lineWidth = Math.max(1, 1.4 / scale);
        ctx.stroke();
      } else {
        ctx.beginPath();
        const r = Math.max(3.5, 5 / Math.sqrt(scale));
        ctx.arc(p.center.x, p.center.y, r, 0, Math.PI * 2);
        if (p.modifier === "chernozem") ctx.fillStyle = "#3f7d4d";
        else if (p.modifier === "ore_ridge") ctx.fillStyle = "#8a5a3b";
        else ctx.fillStyle = "#c98b1e";
        ctx.fill();
        ctx.strokeStyle = "#faf8ef";
        ctx.lineWidth = Math.max(0.8, 1 / scale);
        ctx.stroke();
      }
    }
  }

  // Rivers
  ctx.strokeStyle = "#3886a3";
  ctx.lineWidth = Math.max(2, 2.8 / scale);
  ctx.lineCap = "round";
  for (const b of m.borders) {
    if (!b.river) continue;
    const pa = byId.get(b.a);
    const pb = byId.get(b.b);
    if (!pa || !pb) continue;
    // Find shared edge vertices
    const shared: { x: number; y: number }[] = [];
    for (const va of pa.polygon) {
      for (const vb of pb.polygon) {
        if (Math.hypot(va.x - vb.x, va.y - vb.y) < 1.5) {
          shared.push(va);
        }
      }
    }
    if (shared.length >= 2) {
      ctx.beginPath();
      ctx.moveTo(shared[0].x, shared[0].y);
      ctx.lineTo(shared[1].x, shared[1].y);
      ctx.stroke();
    }
  }

  ctx.restore();
}

function resize() {
  const canvas = el.value;
  if (!canvas) return;
  const rect = canvas.getBoundingClientRect();
  if (rect.width < 2 || rect.height < 2) return;
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  const nextW = Math.round(rect.width * dpr);
  const nextH = Math.round(rect.height * dpr);
  const sizeChanged = nextW !== canvas.width || nextH !== canvas.height;
  w = rect.width;
  h = rect.height;
  if (sizeChanged) {
    const first = canvas.width <= 1 || canvas.height <= 1;
    const wasAtFit = fitScale > 0 && Math.abs(scale - fitScale) < fitScale * 0.05;
    canvas.width = nextW;
    canvas.height = nextH;
    computeBounds(first || wasAtFit);
    draw();
  }
}

function zoom(factor: number) {
  scale = Math.max(fitScale * 0.6, Math.min(fitScale * 6, scale * factor));
  draw();
}

function resetView() {
  computeBounds();
  draw();
}

function onWheel(e: WheelEvent) {
  e.preventDefault();
  zoom(e.deltaY < 0 ? 1.18 : 1 / 1.18);
}

function onPointerDown(e: PointerEvent) {
  dragging = true;
  lastX = e.clientX;
  lastY = e.clientY;
  (e.target as HTMLElement).setPointerCapture(e.pointerId);
}

function onPointerMove(e: PointerEvent) {
  if (!dragging) return;
  const dx = e.clientX - lastX;
  const dy = e.clientY - lastY;
  lastX = e.clientX;
  lastY = e.clientY;
  cx -= dx / scale;
  cy -= dy / scale;
  draw();
}

function onPointerUp() {
  dragging = false;
}

watch(
  () => [props.map, props.waterMode],
  () => {
    computeBounds(true);
    scheduleDraw();
  },
);

onMounted(() => {
  if (el.value) {
    observer = new ResizeObserver(resize);
    observer.observe(el.value);
    resize();
    if (props.map?.provinces.length) {
      computeBounds(true);
      draw();
    }
  }
});

onUnmounted(() => {
  if (rafId) cancelAnimationFrame(rafId);
  observer?.disconnect();
});
</script>
<template>
  <div class="preview-stage">
    <canvas
      ref="el"
      @wheel="onWheel"
      @pointerdown="onPointerDown"
      @pointermove="onPointerMove"
      @pointerup="onPointerUp"
      @pointercancel="onPointerUp"
    />
    <div v-if="loading" class="preview-busy">Обновляем…</div>
    <div v-if="!hideOverlay" class="preview-controls">
      <button type="button" title="Приблизить" aria-label="Приблизить" @click="zoom(1.3)">
        <Plus :size="16" />
      </button>
      <button type="button" title="Отдалить" aria-label="Отдалить" @click="zoom(1 / 1.3)">
        <Minus :size="16" />
      </button>
      <button
        type="button"
        title="Показать всю карту"
        aria-label="Показать всю карту"
        @click="resetView"
      >
        <LocateFixed :size="16" />
      </button>
    </div>
    <div v-if="!hideOverlay" class="preview-legend">
      <span><i class="dot chernozem" />Чернозём</span>
      <span><i class="dot ore" />Руда</span>
      <span><i class="dot is-trade" />Торговый</span>
      <span><i class="dot grand" />Великий узел</span>
      <span><i class="line river" />Река</span>
    </div>
  </div>
</template>
<style scoped>
.preview-stage {
  position: relative;
  width: 100%;
  height: 100%;
  min-height: 0;
  border-radius: var(--r-lg);
  overflow: hidden;
  border: 1px solid var(--line);
  background: #c4dde3;
}
canvas {
  display: block;
  width: 100%;
  height: 100%;
  cursor: grab;
  touch-action: none;
}
canvas:active {
  cursor: grabbing;
}
.preview-busy {
  position: absolute;
  top: 12px;
  left: 12px;
  padding: 6px 10px;
  border-radius: 6px;
  background: rgba(16, 52, 67, 0.86);
  color: var(--paper);
  font-size: 12px;
  font-weight: 500;
  pointer-events: none;
}
.preview-controls {
  position: absolute;
  top: 12px;
  right: 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.preview-controls button {
  width: 34px;
  height: 34px;
  padding: 0;
  display: grid;
  place-items: center;
  border-radius: 8px;
  background: rgba(250, 248, 239, 0.92);
  color: var(--ink);
  border: 1px solid rgba(25, 36, 40, 0.16);
}
.preview-controls button:hover {
  background: #fff;
}
.preview-legend {
  position: absolute;
  left: 10px;
  right: 10px;
  bottom: 10px;
  display: flex;
  flex-wrap: wrap;
  justify-content: center;
  gap: 6px 14px;
  padding: 7px 14px;
  border-radius: 999px;
  background: rgba(249, 246, 238, 0.94);
  backdrop-filter: blur(8px);
  color: var(--ink);
  font-size: 11.5px;
  font-weight: 500;
  border: 1px solid rgba(24, 48, 59, 0.14);
  box-shadow: 0 4px 14px rgba(24, 48, 59, 0.1);
}
.preview-legend span {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  white-space: nowrap;
}
.dot {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  display: inline-block;
  flex-shrink: 0;
}
.dot.chernozem {
  background: #3f7d4d;
}
.dot.ore {
  background: #8a5a3b;
}
.dot.is-trade {
  background: #c98b1e;
}
.dot.grand {
  background: #f4c042;
  border: 1.5px solid #4d2f0c;
  transform: rotate(45deg);
  border-radius: 1px;
}
.line.river {
  width: 14px;
  height: 3px;
  border-radius: 2px;
  background: #3886a3;
  display: inline-block;
  flex-shrink: 0;
}
</style>
