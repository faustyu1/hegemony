<script setup lang="ts" generic="T extends string | number">
import { Check, ChevronDown, Search } from "@lucide/vue";
import { computed, nextTick, ref } from "vue";
import GameDialog from "./GameDialog.vue";

const props = defineProps<{
  label: string;
  options: readonly { id: T; name: string; detail?: string; color?: string }[];
  searchable?: boolean;
}>();
const model = defineModel<T>({ required: true });
const open = ref(false),
  query = ref("");
const list = ref<HTMLElement>();
const current = computed(() => props.options.find((o) => o.id === model.value));
const matches = computed(() => {
  const q = query.value.trim().toLocaleLowerCase("ru");
  if (!q) return props.options;
  return props.options.filter(
    (o) =>
      String(o.id) === q ||
      o.name.toLocaleLowerCase("ru").includes(q) ||
      o.detail?.toLocaleLowerCase("ru").includes(q),
  );
});
async function show() {
  query.value = "";
  open.value = true;
  await nextTick();
  list.value?.querySelector("[aria-pressed=true]")?.scrollIntoView({ block: "nearest" });
}
function step(n: number) {
  const buttons = list.value?.querySelectorAll("button");
  if (!buttons?.length) return;
  const i =
    document.activeElement instanceof HTMLButtonElement
      ? Array.from(buttons).indexOf(document.activeElement)
      : -1;
  buttons[Math.min(buttons.length - 1, Math.max(0, i + n))]?.focus();
}
</script>
<template>
  <button
    type="button"
    class="choose"
    :aria-label="label"
    aria-haspopup="dialog"
    :aria-expanded="open"
    @click="show"
  >
    <slot /><span>{{ current?.name ?? label }}</span><ChevronDown />
  </button>
  <GameDialog v-if="open" :title="label" @close="open = false" v-slot="{ close }">
    <div class="options">
      <label v-if="searchable" class="search"
        ><Search /><input
          type="search"
          @keydown.down.prevent="step(1)"
          @keydown.up.prevent="step(-1)"
          v-model="query"
          placeholder="Название или номер"
          aria-label="Поиск"
          @keydown.enter.prevent="list?.querySelector('button')?.click()"
        ></label
      >
      <div ref="list" class="choice-list">
        <button
          type="button"
          v-for="o in matches"
          :key="o.id"
          @keydown.down.prevent="step(1)"
          @keydown.up.prevent="step(-1)"
          :aria-pressed="model === o.id"
          @click="
            model = o.id;
            close();
          "
        >
          <i v-if="o.color" :style="{ backgroundColor: o.color }"></i
          ><span>{{ o.name }}<small v-if="o.detail">{{ o.detail }}</small></span><Check
            v-if="model === o.id"
          />
        </button>
        <p v-if="!matches.length">Совпадений нет.</p>
      </div>
    </div>
  </GameDialog>
</template>
