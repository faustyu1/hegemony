<script setup lang="ts">
import { X } from "@lucide/vue";
import { onMounted, onUnmounted, ref, useId } from "vue";

const props = defineProps<{ title: string; busy?: boolean }>();
const emit = defineEmits<{ close: [] }>();
const el = ref<HTMLDialogElement>();
const id = useId();
const leaving = ref(false);
let timer: number;
function close() {
  if (leaving.value || props.busy) return;
  leaving.value = true;
  timer = window.setTimeout(
    () => {
      el.value?.close();
      emit("close");
    },
    matchMedia("(prefers-reduced-motion: reduce)").matches ? 0 : 130,
  );
}
function outside(e: MouseEvent) {
  if (e.target !== el.value) return;
  const box = el.value.getBoundingClientRect();
  if (e.clientX < box.left || e.clientX > box.right || e.clientY < box.top || e.clientY > box.bottom)
    close();
}
onMounted(() => {
  el.value?.showModal();
  el.value?.querySelector<HTMLElement>("[data-focus]")?.focus();
});
onUnmounted(() => {
  clearTimeout(timer);
  el.value?.close();
});
</script>
<template>
  <Teleport to="body"
    ><dialog
      ref="el"
      class="game-dialog"
      :aria-labelledby="id"
      :class="{ leaving }"
      @cancel.prevent="close"
      @pointerdown="outside"
    >
      <div class="row modal-head">
        <h2 :id="id">{{ title }}</h2>
        <button type="button" aria-label="Закрыть" :disabled="busy" @click="close"><X /></button>
      </div>
      <slot :close="close" />
    </dialog></Teleport
  >
</template>
