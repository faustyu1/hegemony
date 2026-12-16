<script setup lang="ts">
import { ChevronDown, ChevronUp } from "@lucide/vue";
import { computed, ref } from "vue";

defineProps<{ caption: string }>();
const stage = ref(1);
const dragHeight = ref<number>();
const root = ref<HTMLElement>();
let start = 0,
  base = 0,
  distance = 0;
const height = computed(() =>
  dragHeight.value === undefined ? ["58px", "49dvh", "76dvh"][stage.value] : `${dragHeight.value}px`,
);
function down(e: PointerEvent) {
  const target = e.currentTarget as HTMLElement;
  target.setPointerCapture(e.pointerId);
  base = root.value?.offsetHeight ?? 0;
  start = e.clientY;
  distance = 0;
}
function move(e: PointerEvent) {
  if (!(e.currentTarget as HTMLElement).hasPointerCapture(e.pointerId)) return;
  distance = start - e.clientY;
  dragHeight.value = Math.max(58, Math.min(window.innerHeight * 0.76, base + distance));
}
function up(e: PointerEvent) {
  if (e.type !== "pointercancel" && Math.abs(distance) > 12) {
    const ratio = (base + distance) / window.innerHeight;
    const next = ratio < 0.29 ? 0 : ratio > 0.625 ? 2 : 1;
    stage.value = next === stage.value ? Math.max(0, Math.min(2, next + Math.sign(distance))) : next;
  }
  dragHeight.value = undefined;
}
function cycle(e: MouseEvent) {
  if (!e.detail || Math.abs(distance) <= 12) stage.value = (stage.value + 1) % 3;
}
</script>
<template>
  <aside
    ref="root"
    :class="['province-sheet', { minimized: stage === 0, dragging: dragHeight !== undefined }]"
    :style="{ '--sheet-height': height }"
  >
    <button
      type="button"
      class="grip"
      aria-label="Высота панели"
      :aria-expanded="stage !== 0"
      @pointerdown="down"
      @pointermove="move"
      @pointerup="up"
      @pointercancel="up"
      @click="cycle"
      @keydown.up.prevent="stage = Math.min(2, stage + 1)"
      @keydown.down.prevent="stage = Math.max(0, stage - 1)"
    >
      <span>{{ caption }}</span><i></i><ChevronDown v-if="stage === 2" /><ChevronUp v-else />
    </button>
    <slot />
  </aside>
</template>
