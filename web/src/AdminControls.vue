<script setup lang="ts">
import {
  Archive,
  ArrowRight,
  Download,
  Pause,
  Play,
  SkipForward,
  SlidersHorizontal,
  Trash2,
} from "@lucide/vue";
import { computed, nextTick, ref } from "vue";
import { adminHeaders, amount, type Model, request } from "./api";
import GameDialog from "./ui/GameDialog.vue";

const props = defineProps<{ data: Model["Audit"]; roomCode?: string }>();
const emit = defineEmits<{ refresh: [] }>();
type Country = Model["AdminCountry"];
type Action = Model["AdminAction"]["action"];
const restricted = computed(
  () => props.data.final || props.data.night || props.data.clock?.phase === "processing",
);
const phaseLabel = computed(
  () =>
    ({ night: "Ночь до 09:00 МСК", processing: "Идёт расчёт", paused: "На паузе", day: "Игра идёт" })[
      props.data.clock?.phase
    ],
);
const titles: Record<Action, string> = {
  finish: "Завершить сезон",
  pause: "Приостановить игру",
  resume: "Продолжить игру",
  advance: "Провести день",
  backup: "Создать копию",
  delete: "Удалить страну",
  adjust: "Изменить ресурсы",
};
const past: Record<string, string> = {
  finish: "Сезон завершён",
  pause: "Игра приостановлена",
  resume: "Игра возобновлена",
  advance: "День проведён",
  backup: "Копия создана",
  delete: "Страна удалена",
  adjust: "Ресурсы изменены",
};
const choice = ref<Action>(),
  target = ref<Country>();
const busy = ref(false),
  error = ref(""),
  notice = ref(""),
  reason = ref(""),
  confirmation = ref(""),
  filter = ref("");
const day = ref(0);
const resources = { gold: "Золото", food: "Провизия", industry: "Промышленность" };
const delta = ref({ gold: 0, food: 0, industry: 0 });
const result = computed(() => ({
  gold: Math.round(Number(delta.value.gold) * 100),
  food: Math.round(Number(delta.value.food) * 100),
  industry: Math.round(Number(delta.value.industry) * 100),
}));
const allowed = computed(() => {
  if (busy.value) return false;
  if (choice.value === "finish")
    return confirmation.value === "ЗАВЕРШИТЬ" && reason.value.trim().length >= 3;
  if (choice.value === "delete")
    return target.value && confirmation.value === target.value.name && reason.value.trim().length >= 3;
  if (choice.value !== "adjust") return true;
  return (
    !!target.value &&
    reason.value.trim().length >= 3 &&
    Object.values(result.value).some((v) => v !== 0) &&
    Object.entries(result.value).every(
      ([k, v]) =>
        Number.isSafeInteger(v) &&
        Math.abs(v) <= 100000000 &&
        Number(target.value?.[k as keyof typeof resources]) + v >= 0,
    )
  );
});
const countries = computed(() =>
  props.data.countries.filter((c) => c.name.toLowerCase().includes(filter.value.toLowerCase())),
);
const tabs = ["Страны", "Копии", "Действия"];
const tab = ref(tabs[0]);
function ask(a: Action, c?: Country) {
  choice.value = a;
  target.value = c;
  day.value = props.data.tick;
  error.value = "";
  notice.value = "";
  reason.value = "";
  confirmation.value = "";
  delta.value = { gold: 0, food: 0, industry: 0 };
}
async function submit(close: () => void) {
  const action = choice.value;
  if (!allowed.value || !action) return;
  const expectedTick = day.value;
  const countryId = target.value?.id ?? 0;
  const details = { expectedTick, countryId, reason: reason.value.trim() };
  const data: Model["AdminAction"] =
    action === "finish"
      ? { action, expectedTick, reason: reason.value.trim(), confirm: "ЗАВЕРШИТЬ" }
      : action === "delete"
        ? { ...details, action, confirm: confirmation.value }
        : action === "adjust"
          ? { ...details, action, ...result.value }
          : { action, expectedTick };
  busy.value = true;
  try {
    const path = props.roomCode
      ? `/admin/actions?room=${encodeURIComponent(props.roomCode)}`
      : "/admin/actions";
    await request<Model["AdminResult"]>(path, {
      method: "POST",
      headers: { "Content-Type": "application/json", "Idempotency-Key": crypto.randomUUID() },
      body: JSON.stringify(data),
    });
    notice.value = past[action];
    if (action === "backup") tab.value = "Копии";
    busy.value = false;
    await nextTick();
    close();
    emit("refresh");
  } catch (e) {
    error.value = (e as Error).message;
    emit("refresh");
  } finally {
    busy.value = false;
  }
}
async function download(name: string) {
  try {
    const res = await fetch(`/api/v1/admin/backups/${name}`, { headers: adminHeaders() });
    if (!res.ok) throw Error();
    const a = document.createElement("a");
    a.href = URL.createObjectURL(await res.blob());
    a.download = name;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 30000);
  } catch {
    notice.value = "Копия недоступна. Обновите список.";
  }
}
</script>
<template>
  <section class="admin-tools">
    <div class="row admin-actions">
      <h1>День {{ data.tick }} <small>{{ data.final ? "Сезон завершён" : phaseLabel }}</small></h1>
      <div>
        <button
          type="button"
          v-if="!data.final"
          class="admin-main"
          :disabled="data.clock?.phase === 'processing'"
          @click="ask(data.paused ? 'resume' : 'pause')"
        >
          <Play v-if="data.paused" /><Pause v-else />{{ data.paused ? "Продолжить" : "Пауза" }}
        </button>
        <button type="button" @click="ask('advance')" :disabled="data.paused || restricted">
          <SkipForward />Провести день
        </button>
        <button type="button" v-if="!data.final" class="danger" @click="ask('finish')">
          Завершить сезон
        </button>
        <button type="button" @click="ask('backup')"><Archive />Создать копию</button>
      </div>
    </div>
    <p v-if="notice" role="status">{{ notice }}</p>
    <nav>
      <button
        v-for="name in tabs"
        :key="name"
        type="button"
        :aria-pressed="tab === name"
        @click="tab = name"
      >
        {{ name }}
      </button>
    </nav>
    <div class="admin-section tab-body" :key="tab">
      <template v-if="tab === 'Страны'">
        <input
          v-if="data.countries.length > 4"
          type="search"
          aria-label="Поиск стран"
          placeholder="Поиск стран"
          v-model="filter"
        >
        <p v-if="!countries.length">Стран пока нет.</p>
        <div class="admin-row" v-for="c in countries" :key="c.id">
          <div>
            <b><i :style="{ backgroundColor: c.color }"></i>{{ c.name }}</b
            ><small>Столица №{{ c.capitalId }} · Игроков {{ c.members }}</small>
          </div>
          <div>
            <b>{{ amount(c.gold) }} золота</b
            ><small>Еда {{ amount(c.food) }} · Пром. {{ amount(c.industry) }}</small>
          </div>
          <div><b>{{ amount(c.turnover) }} из 300</b><small>Оборот за 8 дней</small></div>
          <div class="row">
            <button type="button" :disabled="restricted" @click="ask('adjust', c)">
              <SlidersHorizontal />Ресурсы
            </button><button
              type="button"
              class="danger"
              :disabled="restricted"
              :aria-label="`Удалить ${c.name}`"
              @click="ask('delete', c)"
            >
              <Trash2 />
            </button>
          </div>
        </div>
      </template>
      <template v-else-if="tab === 'Копии'">
        <p v-if="!data.backups.length">Копий пока нет.</p>
        <div v-for="b in data.backups" :key="b.name" class="row admin-record">
          <span
            >День {{ b.tick }} · {{ new Date(b.createdAt).toLocaleString("ru-RU")
            }}<small>{{ b.name }}</small></span
          >
          <button type="button" @click="download(b.name)"><Download />Скачать</button>
        </div>
      </template>
      <template v-else>
        <p v-if="!data.history.length">Действий пока нет.</p>
        <div v-for="item in data.history" :key="item.id" class="row admin-record">
          <span>{{ past[item.action] }} {{ item.country }}<small>{{ item.reason }}</small></span>
          <span
            >День {{ item.tick }} · {{ item.actor
            }}<small>{{ new Date(item.createdAt).toLocaleString("ru-RU") }}</small></span
          >
        </div>
      </template>
    </div>
  </section>
  <GameDialog
    v-if="choice"
    :title="titles[choice]"
    :busy="busy"
    @close="choice = undefined"
    v-slot="{ close }"
  >
    <form class="manage-form" @submit.prevent="submit(close)">
      <p v-if="choice === 'pause'">
        Все игроки смогут смотреть карту и отчёты. Ход времени, покупки и стройка остановятся.
      </p>
      <p v-else-if="choice === 'resume'">
        Вернётся обычное расписание с ночной паузой до 09:00 МСК. Пропущенные за ручную паузу дни не
        начисляются.
      </p>
      <p v-else-if="choice === 'backup'">
        Сервер сохранит всю базу мира на день {{ day }}. Архив появится во вкладке «Копии».
      </p>
      <p v-else-if="choice === 'advance'">
        Сервер сохранит копию и начнёт день {{ day + 1 }} для всех стран. Это дополнительный расчёт.
        Время следующего планового расчёта останется прежним.
      </p>
      <template v-else-if="choice === 'finish'"
        ><p>
          Сервер сохранит копию мира, вернёт резервы, зафиксирует рейтинг и навсегда остановит этот
          сезон. Продолжить игру в нём будет нельзя.
        </p>
        <label>Причина<input v-model="reason" minlength="3" maxlength="200" required></label>
        <label>Введите ЗАВЕРШИТЬ<input v-model="confirmation" required autocomplete="off"></label>
      </template>
      <template v-else-if="target">
        <p v-if="choice === 'delete'">
          Сначала сохраним копию. «{{ target.name }}» исчезнет с карты, постройки и запасы будут списаны,
          заявки закроются. История сохранится.
        </p>
        <template v-else>
          <b>{{ target.name }}</b>
          <p>Введите прибавку или сумму со знаком минус для списания.</p>
          <label v-for="(label, k) in resources" :key="k" class="adjustment">
            <span
              >{{ label
              }}<small
                >{{ amount(target[k]) }} <ArrowRight /> {{ amount(target[k] + result[k]) }}</small
              ></span
            >
            <input
              v-model.number="delta[k]"
              type="number"
              step=".01"
              :min="Math.max(-1000000, -target[k] / 100)"
              max="1000000"
              :aria-label="label"
            >
          </label>
        </template>
        <label>Причина<input v-model="reason" required minlength="3" maxlength="200"></label>
        <label v-if="choice === 'delete'"
          >Введите «{{ target.name }}» для подтверждения<input
            v-model="confirmation"
            autocomplete="off"
            required
          ></label
        >
      </template>
      <p role="alert" v-if="error">{{ error }}</p>
      <button
        type="submit"
        class="primary"
        :class="{ destructive: choice === 'delete' || choice === 'finish' }"
        :disabled="!allowed"
      >
        {{ busy ? "Выполняется…" : titles[choice] }}
      </button>
    </form>
  </GameDialog>
</template>
