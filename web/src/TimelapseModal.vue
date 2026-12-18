<script setup lang="ts">
import { Pause, Play, X } from "@lucide/vue";
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import { fetchTimelapse, type Province, type TimelapseData } from "./api";

const props = defineProps<{ provinces: Province[] }>();
const emit = defineEmits<{ close: [] }>();

const canvasEl = ref<HTMLCanvasElement>();
const data = ref<TimelapseData>();
const loading = ref(true);
const error = ref("");
const index = ref(0);
const playing = ref(false);
const speed = ref<1 | 2 | 4>(1);
let timer = 0;

const frames = computed(() => data.value?.frames ?? []);
const currentFrame = computed(() => frames.value[index.value]);

const activeLegend = computed(() => {
  const f = currentFrame.value;
  const cmap = data.value?.countries ?? {};
  if (!f) return [];
  const counts = new Map<string, number>();
  for (const oid of f.owners) {
    if (oid > 0) {
      const k = String(oid);
      counts.set(k, (counts.get(k) ?? 0) + 1);
    }
  }
  return [...counts.entries()]
    .map(([k, n]) => ({
      id: k,
      name: cmap[k]?.name ?? `#${k}`,
      color: cmap[k]?.color ?? "#667",
      lands: n,
    }))
    .sort((a, b) => b.lands - a.lands)
    .slice(0, 10);
});

let bounds = { left: 0, top: 0, width: 1000, height: 1000 };
function computeBounds() {
  let minX = Infinity,
    minY = Infinity,
    maxX = -Infinity,
    maxY = -Infinity;
  for (const p of props.provinces) {
    for (const pt of p.polygon) {
      if (pt.x < minX) minX = pt.x;
      if (pt.y < minY) minY = pt.y;
      if (pt.x > maxX) maxX = pt.x;
      if (pt.y > maxY) maxY = pt.y;
    }
  }
  if (!Number.isFinite(minX)) return;
  const pad = 40;
  bounds = {
    left: minX - pad,
    top: minY - pad,
    width: maxX - minX + pad * 2,
    height: maxY - minY + pad * 2,
  };
}

function draw() {
  const canvas = canvasEl.value;
  const f = currentFrame.value;
  if (!canvas || !f) return;
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  const dpr = Math.min(window.devicePixelRatio || 1, 2);
  const w = canvas.clientWidth || 640;
  const h = canvas.clientHeight || 420;
  if (canvas.width !== Math.round(w * dpr) || canvas.height !== Math.round(h * dpr)) {
    canvas.width = Math.round(w * dpr);
    canvas.height = Math.round(h * dpr);
  }
  ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  ctx.fillStyle = "#14424f";
  ctx.fillRect(0, 0, w, h);

  const scale = Math.min(w / bounds.width, h / bounds.height);
  const ox = (w - bounds.width * scale) / 2 - bounds.left * scale;
  const oy = (h - bounds.height * scale) / 2 - bounds.top * scale;
  ctx.save();
  ctx.translate(ox, oy);
  ctx.scale(scale, scale);
  const cmap = data.value?.countries ?? {};
  for (let i = 0; i < props.provinces.length; i++) {
    const p = props.provinces[i];
    if (p.polygon.length < 3) continue;
    const oid = f.owners[i] ?? 0;
    ctx.beginPath();
    ctx.moveTo(p.polygon[0].x, p.polygon[0].y);
    for (let j = 1; j < p.polygon.length; j++) {
      ctx.lineTo(p.polygon[j].x, p.polygon[j].y);
    }
    ctx.closePath();
    ctx.fillStyle = oid > 0 ? (cmap[String(oid)]?.color ?? "#889") : "#b5c69d";
    ctx.fill();
    ctx.strokeStyle = "#163b42";
    ctx.lineWidth = Math.max(0.8, 1.4 / scale);
    ctx.stroke();
  }
  ctx.restore();
}

function stop() {
  playing.value = false;
  clearInterval(timer);
}

function togglePlay() {
  if (playing.value) {
    stop();
    return;
  }
  if (frames.value.length <= 1) return;
  if (index.value >= frames.value.length - 1) index.value = 0;
  playing.value = true;
  clearInterval(timer);
  timer = window.setInterval(
    () => {
      if (index.value >= frames.value.length - 1) {
        stop();
        return;
      }
      index.value++;
    },
    Math.round(700 / speed.value),
  );
}

function cycleSpeed() {
  speed.value = speed.value === 1 ? 2 : speed.value === 2 ? 4 : 1;
  if (playing.value) {
    stop();
    togglePlay();
  }
}

watch([index, data], draw);

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape") emit("close");
}

onMounted(async () => {
  window.addEventListener("keydown", onKey);
  computeBounds();
  try {
    data.value = await fetchTimelapse();
    index.value = Math.max(0, (data.value.frames?.length ?? 1) - 1);
    requestAnimationFrame(draw);
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось загрузить таймлапс.";
  } finally {
    loading.value = false;
  }
});

onUnmounted(() => {
  stop();
  window.removeEventListener("keydown", onKey);
});
</script>
<template>
  <div
    class="tl-backdrop"
    role="dialog"
    aria-modal="true"
    aria-label="Таймлапс партии"
    @click.self="emit('close')"
    @keydown.esc="emit('close')"
  >
    <article class="tl-shell">
      <div class="tl-head">
        <div>
          <h2>Таймлапс партии</h2>
          <p v-if="currentFrame">День {{ currentFrame.tick }}</p>
        </div>
        <button type="button" class="tl-close" aria-label="Закрыть" @click="emit('close')">
          <X :size="20" />
        </button>
      </div>
      <div class="tl-stage">
        <p v-if="loading" class="tl-msg">Загружаем историю карты…</p>
        <p v-else-if="error" class="tl-msg" role="alert">{{ error }}</p>
        <p v-else-if="!frames.length" class="tl-msg">Снимков карты пока нет.</p>
        <canvas v-show="!loading && !error && frames.length" ref="canvasEl" />
      </div>
      <div v-if="frames.length" class="tl-controls">
        <button
          type="button"
          class="tl-play"
          @click="togglePlay"
          :aria-label="playing ? 'Пауза' : 'Воспроизвести'"
        >
          <Pause v-if="playing" :size="16" /><Play v-else :size="16" />
        </button>
        <input
          type="range"
          min="0"
          :max="Math.max(0, frames.length - 1)"
          v-model.number="index"
          aria-label="День"
        >
        <button type="button" class="tl-speed" @click="cycleSpeed">{{ speed }}×</button>
      </div>
      <div v-if="activeLegend.length" class="tl-legend">
        <span v-for="c in activeLegend" :key="c.id">
          <i :style="{ background: c.color }" />{{ c.name }} ({{ c.lands }})
        </span>
      </div>
    </article>
  </div>
</template>
<style scoped>
.tl-backdrop {
  position: fixed;
  inset: 0;
  z-index: 65;
  background: #081e27c4;
  backdrop-filter: blur(4px);
  display: grid;
  place-items: center;
  padding: 16px;
}
.tl-shell {
  width: min(860px, 100%);
  max-height: 92dvh;
  background: var(--paper);
  border-radius: var(--r-lg);
  border: 1px solid rgba(227, 186, 97, 0.28);
  overflow: hidden;
  display: flex;
  flex-direction: column;
  box-shadow: 0 24px 64px rgba(4, 16, 22, 0.52);
}
.tl-head {
  background: linear-gradient(180deg, #103240 0%, var(--deep) 100%);
  color: var(--paper);
  border-bottom: 1px solid rgba(227, 186, 97, 0.34);
  padding: 14px 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.tl-head h2 {
  margin: 0;
  font: 600 19px / 1.2 var(--serif);
}
.tl-head p {
  margin: 2px 0 0;
  font-size: 13px;
  color: var(--gold);
  font-weight: 600;
}
.tl-close {
  width: 38px;
  height: 38px;
  min-height: 38px;
  border-radius: 8px;
  background: #ffffff18;
  color: var(--paper);
}
.tl-stage {
  position: relative;
  width: 100%;
  height: min(460px, 52dvh);
  background: #14424f;
  display: grid;
  place-items: center;
}
.tl-stage canvas {
  position: static;
  width: 100%;
  height: 100%;
  cursor: default;
}
.tl-msg {
  color: var(--paper);
  font-size: 14px;
}
.tl-controls {
  display: flex;
  align-items: center;
  gap: 12px;
  padding: 12px 18px;
  border-top: 1px solid var(--line);
}
.tl-controls input[type="range"] {
  flex: 1;
  accent-color: var(--ink);
}
.tl-play,
.tl-speed {
  min-height: 36px;
  padding: 0 12px;
  border-radius: 8px;
  background: var(--ink);
  color: var(--paper);
  font-size: 13px;
  font-weight: 600;
}
.tl-speed {
  background: #163c4118;
  color: var(--ink);
}
.tl-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 14px;
  padding: 0 18px 14px;
  font-size: 12.5px;
  color: var(--ink);
}
.tl-legend span {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.tl-legend i {
  width: 10px;
  height: 10px;
  border-radius: 3px;
  display: inline-block;
}
@media (max-width: 640px) {
  .tl-backdrop {
    padding: 0;
  }
  .tl-shell {
    width: 100%;
    height: 100dvh;
    max-height: 100dvh;
    border-radius: 0;
  }
}
</style>
