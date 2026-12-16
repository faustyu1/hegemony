<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { amount, command, type Model, request } from "./api";

import GameSelect from "./ui/GameSelect.vue";

const sides = [
  { id: "buy", name: "Купить" },
  { id: "sell", name: "Продать" },
] as const;
const resources = [
  { id: "food", name: "Еда" },
  { id: "industry", name: "Промышленность" },
] as const;
const props = defineProps<{ paused: boolean; country: Model["Country"] }>();
const emit = defineEmits<{ refresh: [] }>();
const orders = ref<Model["OrderList"]["items"]>([]);
const error = ref(""),
  busy = ref(false);
const t = ref<Model["Order"]>({ side: "buy", resource: "food", quantity: 10 });
const total = computed(() => t.value.quantity * (t.value.resource === "food" ? 100 : 300));
const fee = computed(() => Math.ceil(total.value * 0.05));
async function load() {
  try {
    orders.value = (await request<Model["OrderList"]>("/market/orders")).items;
  } catch {
    error.value = "Список заявок недоступен.";
  }
}
async function submit(id?: number) {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    if (id) await command(`/market/orders/${id}/decision`, { action: "cancel" });
    else await command("/market/orders", t.value);
    emit("refresh");
  } catch (e) {
    error.value = String((e as Error).message);
  } finally {
    busy.value = false;
  }
}
watch(() => props.country, load, { immediate: true });
</script>
<template>
  <h2>Биржа</h2>
  <p v-if="country.quarantine">До конца карантина осталось {{ country.quarantine }} дн.</p>
  <form v-else @submit.prevent="submit()">
    <div class="row">
      <GameSelect label="Сторона сделки" v-model="t.side" :options="sides" />
      <GameSelect label="Товар" v-model="t.resource" :options="resources" />
    </div>
    <label
      >Количество<input
        type="number"
        v-model.number="t.quantity"
        step="1"
        min="1"
        max="100"
        required
      ></label
    >
    <p v-if="t.side === 'sell'">После комиссии 5% вы получите {{ amount(total - fee) }} золота.</p>
    <p v-else>В резерв уйдёт {{ amount(total) }} золота.</p>
    <button type="submit" class="primary" :disabled="busy || paused">Разместить заявку</button>
  </form>
  <p v-if="error" role="alert">{{ error }}</p>
  <h2 class="row">Открытые заявки <button type="button" @click="load">Обновить</button></h2>
  <p v-if="!orders.length">Заявок пока нет.</p>
  <div v-for="o in orders" :key="o.id" class="trade row">
    <span
      >{{ o.terms.side === "sell" ? "Продажа" : "Покупка" }} · {{ o.terms.quantity }}
      {{ o.terms.resource === "food" ? "еды" : "пром." }}<small>До дня {{ o.expiresTick }}</small></span
    >
    <button type="button" v-if="o.mine" :disabled="busy || paused" @click="submit(o.id)">
      Отменить
    </button>
  </div>
  <p class="hint">
    Лимит покупок и продаж за 8 дней составит 300 золота вместе с резервами. Объёмы встречных заявок
    должны совпадать. Через 8 дней неиспользованный резерв вернётся.
  </p>
</template>
