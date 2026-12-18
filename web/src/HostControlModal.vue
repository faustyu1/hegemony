<script setup lang="ts">
import { Download, FastForward, Flag, Pause, Play, Shield, X } from "@lucide/vue";
import { computed, onMounted, onUnmounted, ref } from "vue";
import { downloadRoomSave, hostAction, type State } from "./api";
import GameSelect from "./ui/GameSelect.vue";

const props = defineProps<{
  code: string;
  state: State;
}>();

const emit = defineEmits<{
  close: [];
  updated: [];
}>();

const busy = ref(false);
const error = ref("");
const info = ref("");

const finishReason = ref("Итоги партии");
const finishConfirm = ref("");

const selectedCountry = ref(0);
const goldDelta = ref(0);
const foodDelta = ref(0);
const indDelta = ref(0);
const adjustReason = ref("");

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape") emit("close");
}
onMounted(() => window.addEventListener("keydown", onKey));
onUnmounted(() => window.removeEventListener("keydown", onKey));

const countries = computed(() => {
  const seen = new Map<number, { id: number; name: string; color: string }>();
  for (const p of props.state.provinces) {
    if (p.ownerId && !seen.has(p.ownerId)) {
      seen.set(p.ownerId, {
        id: p.ownerId,
        name: p.ownerName ?? `Страна #${p.ownerId}`,
        color: p.ownerColor ?? "#444",
      });
    }
  }
  return [...seen.values()].sort((a, b) => a.name.localeCompare(b.name, "ru"));
});

async function runAction(payload: Parameters<typeof hostAction>[1], successText: string) {
  busy.value = true;
  error.value = "";
  info.value = "";
  try {
    await hostAction(props.code, payload);
    info.value = successText;
    emit("updated");
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось выполнить действие.";
  } finally {
    busy.value = false;
  }
}

function togglePause() {
  const action = props.state.paused ? "resume" : "pause";
  runAction(
    { action, expectedTick: props.state.tick },
    action === "pause" ? "Игра поставлена на паузу" : "Игра возобновлена",
  );
}

function advanceNow() {
  runAction(
    { action: "advance", expectedTick: props.state.tick },
    `Рассчитан день ${props.state.tick + 1}`,
  );
}

function finishSeason() {
  runAction(
    {
      action: "finish",
      expectedTick: props.state.tick,
      reason: finishReason.value.trim(),
      confirm: finishConfirm.value.trim(),
    },
    "Сезон завершён, итоговый рейтинг зафиксирован",
  );
}

function adjustCountry() {
  if (!selectedCountry.value) {
    error.value = "Выберите страну.";
    return;
  }
  runAction(
    {
      action: "adjust",
      expectedTick: props.state.tick,
      countryId: selectedCountry.value,
      gold: Math.round(goldDelta.value * 100),
      food: Math.round(foodDelta.value * 100),
      industry: Math.round(indDelta.value * 100),
      reason: adjustReason.value.trim() || "Корректировка хоста",
    },
    "Ресурсы страны обновлены",
  );
}

async function exportSave() {
  busy.value = true;
  error.value = "";
  info.value = "";
  try {
    await downloadRoomSave(props.code);
    info.value = "Файл сохранения скачан";
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось скачать сохранение.";
  } finally {
    busy.value = false;
  }
}
</script>
<template>
  <div
    class="modal-backdrop"
    role="dialog"
    aria-modal="true"
    @click.self="emit('close')"
    @keydown.esc="emit('close')"
  >
    <div class="modal-shell">
      <div class="modal-head">
        <div class="head-title">
          <Shield :size="20" class="accent" />
          <div>
            <h2>Управление комнатой</h2>
            <p>
              {{ state.roomName || code }} · День {{ state.tick }}
              <template v-if="state.isAdmin"> · Админ</template>
              <template v-else-if="state.isHost"> · Хост</template>
            </p>
          </div>
        </div>
        <button type="button" class="close-btn" aria-label="Закрыть" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div class="modal-body">
        <p v-if="error" class="msg error" role="alert">{{ error }}</p>
        <p v-if="info" class="msg ok">{{ info }}</p>

        <section class="block">
          <h3>Ход времени</h3>
          <div class="btn-row">
            <button
              type="button"
              class="btn secondary"
              :disabled="busy || state.final"
              @click="togglePause"
            >
              <Play v-if="state.paused" :size="16" />
              <Pause v-else :size="16" />
              {{ state.paused ? "Возобновить игру" : "Поставить на паузу" }}
            </button>
            <button
              type="button"
              class="btn btn-primary"
              :disabled="busy || state.paused || state.final"
              @click="advanceNow"
            >
              <FastForward :size="16" /> Рассчитать день сейчас
            </button>
          </div>
          <p class="hint">
            Досрочный расчёт дня сработает сразу и перенесёт таймер следующего тика вперёд.
          </p>
        </section>

        <section class="block">
          <h3>Сохранение партии</h3>
          <div class="btn-row">
            <button type="button" class="btn secondary save-link" :disabled="busy" @click="exportSave">
              <Download :size="16" /> Скачать сохранение (.hegemony.json)
            </button>
          </div>
          <p class="hint">
            Портативный файл с картой, странами и текущим днём. Его можно загрузить обратно в лобби
            кнопкой «Загрузить».
          </p>
        </section>

        <section v-if="state.isAdmin && countries.length && !state.final" class="block">
          <h3>Корректировка ресурсов страны</h3>
          <GameSelect
            label="Страна"
            v-model="selectedCountry"
            :options="[{ id: 0, name: 'Выберите страну' }, ...countries]"
            searchable
          />
          <div class="grid-3">
            <label class="field">
              <span>Золото</span>
              <input v-model.number="goldDelta" type="number" step="50">
            </label>
            <label class="field">
              <span>Еда</span>
              <input v-model.number="foodDelta" type="number" step="50">
            </label>
            <label class="field">
              <span>Пром.</span>
              <input v-model.number="indDelta" type="number" step="20">
            </label>
          </div>
          <label class="field">
            <span>Причина</span>
            <input v-model="adjustReason" type="text" placeholder="Компенсация или правка баланса">
          </label>
          <button
            type="button"
            class="btn secondary"
            :disabled="busy || !selectedCountry"
            @click="adjustCountry"
          >
            Применить корректировку
          </button>
        </section>

        <section v-if="!state.final" class="block danger-block">
          <h3><Flag :size="15" /> Завершить сезон досрочно</h3>
          <label class="field">
            <span>Причина</span>
            <input v-model="finishReason" type="text">
          </label>
          <label class="field">
            <span>Введите слово ЗАВЕРШИТЬ для подтверждения</span>
            <input v-model="finishConfirm" type="text" placeholder="ЗАВЕРШИТЬ">
          </label>
          <button
            type="button"
            class="btn danger"
            :disabled="busy || finishConfirm.trim() !== 'ЗАВЕРШИТЬ'"
            @click="finishSeason"
          >
            Завершить сезон и подвести итоги
          </button>
        </section>
      </div>
    </div>
  </div>
</template>
<style scoped>
.modal-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
  background: rgba(8, 30, 39, 0.72);
  backdrop-filter: blur(4px);
  display: grid;
  place-items: center;
  padding: 16px;
}
.modal-shell {
  width: min(560px, 100%);
  max-height: 90dvh;
  background: var(--paper);
  color: var(--ink);
  border-radius: var(--r-lg);
  border: 1px solid rgba(227, 186, 97, 0.28);
  box-shadow: 0 24px 64px rgba(4, 16, 22, 0.5);
  display: grid;
  grid-template-rows: auto minmax(0, 1fr);
  overflow: hidden;
}
.modal-head {
  background: linear-gradient(180deg, #103240 0%, var(--deep) 100%);
  color: var(--paper);
  border-bottom: 1px solid rgba(227, 186, 97, 0.34);
  padding: 14px 18px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
}
.head-title {
  display: flex;
  align-items: center;
  gap: 12px;
}
.accent {
  color: var(--gold);
}
.head-title h2 {
  margin: 0;
  font: 600 18px / 1.2 var(--serif);
}
.head-title p {
  margin: 4px 0 0;
  font-size: 13px;
  color: rgba(250, 248, 239, 0.78);
}
.close-btn {
  width: 36px;
  height: 36px;
  min-height: 36px;
  border-radius: 8px;
  background: rgba(255, 255, 255, 0.12);
  color: var(--paper);
}
.modal-body {
  padding: 18px;
  overflow-y: auto;
  overscroll-behavior: contain;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.block {
  background: #fffdf7;
  border: 1px solid var(--line);
  border-radius: 12px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.block h3 {
  margin: 0;
  font: 600 16px / 1.25 var(--serif);
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
.btn-row {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}
.btn {
  margin: 0;
  height: 44px;
  min-height: 44px;
  padding: 0 14px;
  border-radius: 8px;
  font-size: 14px;
  font-weight: 600;
}
.btn.btn-primary {
  background: var(--ink);
  color: var(--paper);
  border: 1px solid var(--ink);
}
.btn.secondary {
  border: 1px solid var(--line);
  background: var(--paper);
  color: var(--ink);
}
.btn.danger {
  border: 1px solid #e2b4ae;
  background: #fdf2f0;
  color: #9e3223;
}
.btn:disabled {
  opacity: 0.5;
}
.hint {
  margin: 0;
  font-size: 13px;
  color: var(--muted);
}
.select-input {
  width: 100%;
  height: 40px;
  padding: 0 12px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--paper);
}
.grid-3 {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 8px;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 4px;
  font-size: 13px;
}
.field span {
  color: var(--muted);
  font-weight: 500;
}
.field input {
  min-height: 38px;
  padding: 6px 10px;
  margin-top: 0;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--paper);
  font-size: 14px;
}
.danger-block {
  border-color: #e5c4be;
}
.msg {
  margin: 0;
  padding: 10px 12px;
  border-radius: 8px;
  font-size: 14px;
}
.msg.error {
  background: #f9e2df;
  color: #8f261b;
}
.msg.ok {
  background: #dceddf;
  color: #1a593a;
}
.save-link {
  text-decoration: none;
  grid-column: 1 / -1;
}
@media (max-width: 540px) {
  .modal-backdrop {
    padding: 0;
  }
  .modal-shell {
    width: 100%;
    height: 100dvh;
    max-height: 100dvh;
    border-radius: 0;
  }
  .field input,
  .select-input {
    font-size: 16px;
  }
  .btn-row,
  .grid-3 {
    grid-template-columns: 1fr;
  }
}
</style>
