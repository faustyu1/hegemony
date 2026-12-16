<script setup lang="ts">
import { computed } from "vue";

const props = withDefaults(defineProps<{ label: string; max: number; step?: number; hue?: boolean }>(), {
  step: 1,
});
const model = defineModel<number>({ required: true });
const progress = computed(() => Math.min(100, Math.max(0, (model.value * 100) / props.max)));
</script>
<template>
  <input
    class="game-slider"
    type="range"
    min="0"
    :aria-label="label"
    :step="step"
    :max="max"
    v-model.number="model"
    :class="{ hue }"
    :style="{ '--progress': `${progress}%` }"
  >
</template>
