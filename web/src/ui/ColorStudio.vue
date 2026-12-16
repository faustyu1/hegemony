<script setup lang="ts">
import { computed, ref } from "vue";
import GameDialog from "./GameDialog.vue";
import GameSlider from "./GameSlider.vue";

const model = defineModel<string>({ required: true });
const props = defineProps<{ used: Set<string | undefined> }>();
const open = ref(false),
  hue = ref(0),
  sat = ref(0),
  value = ref(0),
  hex = ref("");
const draft = computed(() => {
  const v = value.value / 100,
    s = sat.value / 100;
  const channel = (n: number) => {
    const k = (n + hue.value / 60) % 6;
    return Math.round(255 * (v - v * s * Math.max(0, Math.min(k, 4 - k, 1))))
      .toString(16)
      .padStart(2, "0");
  };
  return `#${channel(5)}${channel(3)}${channel(1)}`.toUpperCase();
});
function fromHex(raw: string) {
  hex.value = raw;
  if (!/^#?[\da-f]{6}$/i.test(raw)) return;
  const n = Number.parseInt(raw.replace("#", ""), 16);
  const r = n >> 16,
    g = (n >> 8) & 255,
    b = n & 255,
    m = Math.max(r, g, b),
    delta = m - Math.min(r, g, b);
  if (delta)
    hue.value =
      ((m === r ? (g - b) / delta : m === g ? 2 + (b - r) / delta : 4 + (r - g) / delta) * 60 + 360) %
      360;
  value.value = (m * 100) / 255;
  sat.value = m ? (100 * delta) / m : 0;
}
function pick(e: PointerEvent) {
  const area = e.currentTarget as HTMLElement;
  if (e.type === "pointerdown") area.setPointerCapture(e.pointerId);
  if (!area.hasPointerCapture(e.pointerId)) return;
  const rect = area.getBoundingClientRect();
  sat.value = Math.min(100, Math.max(0, (100 * (e.clientX - rect.left)) / rect.width));
  value.value = Math.min(100, Math.max(0, (100 * (rect.bottom - e.clientY)) / rect.height));
  hex.value = draft.value;
}
const valid = computed(() => /^#?[\da-f]{6}$/i.test(hex.value) && !props.used.has(draft.value));
function commit(close: () => void) {
  if (valid.value) {
    model.value = draft.value;
    close();
  }
}
</script>
<template>
  <button
    type="button"
    aria-label="Свой цвет"
    class="palette-wheel"
    aria-haspopup="dialog"
    @click="
      fromHex(model);
      open = true;
    "
  >
    <span :style="{ backgroundColor: model }"></span>
  </button>
  <GameDialog v-if="open" title="Цвет страны" @close="open = false" v-slot="{ close }">
    <div class="color-studio">
      <div
        class="spectrum"
        :style="{ backgroundColor: `hsl(${hue} 100% 50%)` }"
        @pointerdown="pick"
        @pointermove="pick"
        aria-hidden="true"
      >
        <i :style="{ left: `${sat}%`, bottom: `${value}%` }"></i>
      </div>
      <GameSlider
        :model-value="hue"
        @update:model-value="
          hue = $event;
          hex = draft;
        "
        label="Оттенок"
        :max="360"
        hue
      />
      <div class="row">
        <i :style="{ backgroundColor: draft }"></i><input
          aria-label="Цвет в HEX"
          :value="hex"
          maxlength="7"
          @input="fromHex(($event.target as HTMLInputElement).value)"
          @keydown.enter.prevent="commit(close)"
        >
      </div>
      <p v-if="!valid" role="alert">
        {{ used.has(draft) ? "Этот цвет уже занят." : "Введите шесть цифр или букв от A до F." }}
      </p>
      <button
        type="button"
        :disabled="!valid"
        class="primary"
        @click="
          model = draft;
          close();
        "
      >
        Применить цвет
      </button>
    </div>
  </GameDialog>
</template>
