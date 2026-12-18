<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { amount, command, type MarketList, type Model, request } from "./api";
import { events } from "./campaign";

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
const orders = ref<MarketList["items"]>([]);
const prices = ref<{ food: number; industry: number; event?: string }>({
  food: 100,
  industry: 300,
});
const error = ref(""),
  busy = ref(false);
const t = ref<Model["Order"]>({ side: "buy", resource: "food", quantity: 10 });
const unitPrice = computed(() =>
  t.value.resource === "food" ? prices.value.food : prices.value.industry,
);
const worldBuyUnit = computed(() => Math.ceil((unitPrice.value * 135) / 100));
const worldSellUnit = computed(() => Math.max(1, Math.floor((unitPrice.value * 65) / 100)));
const worldTotal = computed(
  () => t.value.quantity * (t.value.side === "buy" ? worldBuyUnit.value : worldSellUnit.value),
);
const total = computed(() => t.value.quantity * unitPrice.value);
const fee = computed(() => Math.ceil(total.value * 0.05));
async function load() {
  try {
    const res = await request<MarketList>("/market/orders");
    orders.value = res.items;
    if (res.prices) prices.value = res.prices;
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
async function submitInstant() {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await command("/market/instant", t.value);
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
  <p class="hint">
    Текущий курс: <b>Еда {{ amount(prices.food) }} зол.</b> ·
    <b>Промышленность {{ amount(prices.industry) }} зол.</b>
    <template v-if="prices.event && events[prices.event]"> · {{ events[prices.event] }} </template>
  </p>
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
    <button type="button" class="light instant-btn" :disabled="busy || paused" @click="submitInstant">
      {{
        t.side === "buy"
          ? `Купить сразу на мировом рынке (${amount(worldTotal)} зол.)`
          : `Продать сразу на мировой рынок (${amount(worldTotal)} зол.)`
      }}
    </button>
  </form>
  <p v-if="error" role="alert">{{ error }}</p>
  <h2 class="row">Открытые заявки <button type="button" @click="load">Обновить</button></h2>
  <p v-if="!orders.length">Заявок пока нет.</p>
  <div v-for="o in orders" :key="o.id" class="trade row">
    <span
      >{{ o.terms.side === "sell" ? "Продажа" : "Покупка" }} · {{ o.terms.quantity }}
      {{ o.terms.resource === "food" ? "еды" : "пром." }} по
      {{ amount(o.unitPrice ?? (o.terms.resource === "food" ? 100 : 300)) }} зол.<small
        >До дня {{ o.expiresTick }}</small
      ></span
    >
    <button type="button" v-if="o.mine" :disabled="busy || paused" @click="submit(o.id)">
      Отменить
    </button>
  </div>
  <p class="hint">
    Лимит оборота за 8 дней — 300 золота (включая резервы и мировой рынок). Встречные заявки игроков
    сводятся автоматически, в том числе <b>частично</b>. Мировой рынок работает мгновенно со спредом
    ±35%, если в стакане пусто. Через 8 дней неиспользованный резерв вернётся.
  </p>
</template>
<style scoped>
.instant-btn {
  margin-top: 8px;
  width: 100%;
}
</style>
