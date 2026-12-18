<script setup lang="ts">
import { ArrowLeft, RefreshCw } from "@lucide/vue";
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from "vue";
import AdminControls from "./AdminControls.vue";
import { amount, fetchAdminRooms, type Model, type RoomSummary, request } from "./api";
import BrandMark from "./BrandMark.vue";

const data = shallowRef<Model["Audit"]>();
const rooms = ref<RoomSummary[]>([]);
const selectedRoom = ref(new URLSearchParams(location.search).get("room") ?? "");
const filter = ref(""),
  error = ref("");
const labels: Record<string, string> = {
  fund_refund: "Возврат из фонда",
  lease: "Аренда",
  barter: "Обмен",
  loot: "Трофеи",
  conquest: "Переход казны",
  migration: "Миграция",
  recruit: "Найм",
  focus: "Исследование",
  colony: "Колонизация",
  collapse: "Списание при гибели страны",
  ruin: "Гибель страны",
  ruin_expired: "Руины исчезли",
  restored: "Город восстановлен",
  restore: "Оплата восстановления",
  capital: "Перенос столицы",
  deposit: "Взнос",
  bridge: "Мост",
  alliance: "Альянс",
  strike: "Удар",
  contract: "Резерв договора",
  admin_adjust: "Правка ресурсов",
  admin_delete: "Списание при удалении",
  cycle: "Круговой платёж",
  opening: "Основание",
  build: "Стройка",
  tick: "Итог дня",
  settle: "Заселение",
  capture: "Захват",
  release: "Освобождение",
  trade: "Сделка",
  order: "Резерв",
  refund: "Возврат",
  settlement: "Зачисление",
  external: "Внешнее изменение",
  repeat: "Частые сделки",
  reverse: "Встречные платежи",
  recapture: "Повторный захват",
  large: "Крупная оплата",
};
const cursors = ref<number[]>([]);
const events = computed(() => data.value?.events ?? []);
const flows = computed(() =>
  (data.value?.flows ?? []).filter((f) =>
    [f.source, f.target, labels[f.kind] ?? f.kind]
      .join(" ")
      .toLowerCase()
      .includes(filter.value.trim().toLowerCase()),
  ),
);
let version = 0;
let debounce = 0;
function page(older: boolean) {
  if (older) {
    const last = events.value.at(-1);
    if (!last || !data.value?.more) return;
    cursors.value.push(last.id);
  } else cursors.value.pop();
  update();
}
watch(filter, () => {
  cursors.value = [];
  version++;
  clearTimeout(debounce);
  debounce = window.setTimeout(update, 250);
});
async function update() {
  const current = ++version;
  const params = new URLSearchParams();
  if (selectedRoom.value) params.set("room", selectedRoom.value);
  const before = cursors.value.at(-1);
  if (before) params.set("before", String(before));
  const q = filter.value.trim();
  if (q)
    params.set(
      "q",
      Object.entries(labels).find(([, v]) => v.toLowerCase() === q.toLowerCase())?.[0] ?? q,
    );
  try {
    const result = await request<Model["Audit"]>(`/audit?${params.toString()}`);
    if (current !== version) return;
    data.value = result;
    error.value = "";
  } catch (e) {
    if (current === version) error.value = (e as Error).message;
  }
}

watch(selectedRoom, (code) => {
  cursors.value = [];
  const u = new URL(location.href);
  if (code) u.searchParams.set("room", code);
  else u.searchParams.delete("room");
  history.replaceState(null, "", u.pathname + u.search);
  update();
});

onMounted(async () => {
  try {
    const res = await fetchAdminRooms();
    rooms.value = res.rooms.filter((r) => r.status !== "lobby");
    if (!selectedRoom.value && rooms.value.length > 0) {
      selectedRoom.value = rooms.value[0].code;
      return;
    }
  } catch {}
  update();
});
const timer = setInterval(() => {
  if (!document.hidden) update();
}, 8000);
onUnmounted(() => {
  clearInterval(timer);
  clearTimeout(debounce);
});
const metrics = computed(() => ({
  "В казне стран": data.value?.available ?? 0,
  "В резерве": data.value?.reserved ?? 0,
  "Сгорело на бирже": data.value?.burned ?? 0,
  Расхождение: data.value?.discrepancy ?? 0,
}));
</script>
<template>
  <div class="audit">
    <header>
      <div class="op-left">
        <a href="/" class="op-back"><ArrowLeft :size="16" />Лобби</a>
        <strong class="op-brand"><BrandMark :size="24" />Управление миром</strong>
      </div>
      <div class="op-right">
        <select v-if="rooms.length" v-model="selectedRoom" class="op-room-select" aria-label="Комната">
          <option v-for="r in rooms" :key="r.code" :value="r.code">
            {{ r.name }} (День {{ r.tick }})
          </option>
        </select>
        <button type="button" @click="update"><RefreshCw />Обновить</button>
      </div>
    </header>
    <article>
      <p v-if="error" role="alert">{{ error }}</p>
      <p v-else-if="!rooms.length && !data?.countries?.length" class="op-empty">
        Запущенных комнат пока нет. Создайте и запустите комнату в лобби, чтобы управлять ею здесь.
      </p>
      <template v-if="data">
        <AdminControls :data="data" :room-code="selectedRoom" @refresh="update" />
        <h2>Контроль экономики</h2>
        <div class="summary">
          <div v-for="(n, k) in metrics" :key="k">
            <p>{{ k }}</p>
            <b :class="{ warn: k === 'Расхождение' && n !== 0 }">{{ amount(n) }}</b>
          </div>
        </div>
        <h2>Сигналы за 8 дней</h2>
        <p v-if="!data.signals.length">Подозрительных операций за этот период нет.</p>
        <button
          type="button"
          v-for="s in data.signals"
          :key="JSON.stringify(s)"
          class="signal"
          @click="filter = s.source"
        >
          <b>{{ labels[s.kind] }}</b
          ><span>{{
            s.via ? [s.source, s.target, s.via, s.source].join(" → ") : [s.source, s.target].join(" / ")
          }}</span><span
            >{{ s.count }} оп. ·
            {{ s.province ? `земля ${s.province}` : `${amount(s.gold)} золота` }}</span
          >
        </button>
        <div class="row heading">
          <h2>Обмен за 8 дней</h2>
          <input
            type="search"
            maxlength="128"
            aria-label="Поиск по журналу"
            placeholder="Страна, операция или ключ"
            v-model="filter"
          >
        </div>
        <p v-if="!flows.length">По этому запросу нет обменов за восемь игровых дней.</p>
        <div v-for="f in flows" :key="JSON.stringify(f)" class="flow">
          <b>{{ f.source }}</b>
          <div>
            <span
              >{{ labels[f.kind] }} · {{ amount(f.gold) }}
              {{ f.kind === "barter" ? "в эквиваленте" : "золота" }} · {{ f.count }} оп.</span
            >
            <div
              class="bar"
              :style="{ height: `${Math.max(3, (14 * f.gold) / flows[0].gold)}px` }"
            ></div>
          </div>
          <b>{{ f.target }}</b>
        </div>
        <h2>Журнал сезона</h2>
        <div class="row" v-if="cursors.length || data.more">
          <button class="light" type="button" :disabled="!cursors.length" @click="page(false)">
            Новее
          </button><span>Стр. {{ cursors.length + 1 }}</span
          ><button class="light" type="button" :disabled="!data.more" @click="page(true)">Старее</button>
        </div>
        <p>
          По 200 записей на странице. Сумма сделки показана до комиссии. Строки зачисления отражают
          фактическое изменение запасов.
        </p>
        <div class="scroll audit-table-wrap">
          <table>
            <thead>
              <tr>
                <th>День</th>
                <th>Событие</th>
                <th>Страна</th>
                <th>Земля</th>
                <th>Золото</th>
                <th>Еда</th>
                <th>Пром.</th>
                <th>Сбор</th>
                <th>Команда</th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="e in events" :key="e.id">
                <td>{{ e.tick }}</td>
                <td>
                  {{ labels[e.kind] ?? e.kind
                  }}<small>{{ new Date(e.createdAt).toLocaleString("ru-RU") }}</small>
                </td>
                <td>{{ e.source }}{{ e.source && e.target ? " → " : "" }}{{ e.target }}</td>
                <td>{{ e.province || "·" }}</td>
                <td>{{ amount(e.gold, true) }}</td>
                <td>{{ amount(e.food, true) }}</td>
                <td>{{ amount(e.industry, true) }}</td>
                <td>{{ amount(e.fee) }}</td>
                <td>
                  <button type="button" :title="e.command" @click="filter = e.command">
                    {{ e.command.slice(0, 10) }}
                  </button>
                </td>
              </tr>
            </tbody>
          </table>
        </div>
        <p v-if="!events.length">Записей нет.</p>
      </template>
    </article>
  </div>
</template>
<style scoped>
.op-left,
.op-right {
  display: flex;
  align-items: center;
  gap: 12px;
}
.op-back {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 36px;
  padding: 0 12px;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.12);
  color: var(--paper);
  text-decoration: none;
  font-size: 13px;
  font-weight: 600;
}
.op-room-select {
  height: 36px;
  padding: 0 12px;
  border-radius: 8px;
  border: 1px solid rgba(255, 255, 255, 0.25);
  background: rgba(255, 255, 255, 0.12);
  color: var(--paper);
  font-size: 13px;
  font-weight: 500;
}
.op-room-select option {
  color: var(--ink);
  background: var(--paper);
}
.op-empty {
  padding: 16px;
  border-radius: var(--r-md);
  background: var(--card);
  border: 1px solid var(--line);
  color: var(--muted);
}
.op-brand {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  font: 600 19px / 1 var(--serif);
}
.audit-table-wrap {
  max-height: 62dvh;
  overflow: auto;
  border: 1px solid var(--line);
  border-radius: var(--r-md);
  background: var(--card);
}
.audit-table-wrap thead th {
  position: sticky;
  top: 0;
  z-index: 2;
  background: #ece6d6;
  border-bottom: 1px solid var(--line);
}
</style>
