<script setup lang="ts">
import { ArrowLeft, Dices, Globe, Lock, RefreshCw, ShieldCheck } from "@lucide/vue";
import { onMounted, ref, watch } from "vue";
import {
  type AntiBotConfig,
  createRoom,
  type MapConfig,
  type MapStats,
  previewMap,
  type RoomConfigInput,
  type RoomDetail,
  updateRoom,
  type WaterMode,
  type WorldMap,
} from "./api";
import BrandMark from "./BrandMark.vue";
import MapPreviewCanvas from "./MapPreviewCanvas.vue";

const props = defineProps<{
  editing?: RoomDetail;
}>();

const emit = defineEmits<{
  back: [];
  created: [code: string];
  updated: [];
}>();

const name = ref(props.editing?.name ?? "");
const visibility = ref<"public" | "private">(props.editing?.visibility ?? "private");
const maxPlayers = ref(props.editing?.maxPlayers ?? 12);
const botsCount = ref(props.editing?.botsCount ?? 0);
const allowLateJoin = ref(props.editing?.allowLateJoin ?? false);
const antiBot = ref<AntiBotConfig>({
  enabled: props.editing?.antiBot?.enabled ?? false,
  requireTelegram: props.editing?.antiBot?.requireTelegram ?? true,
  requireAvatar: props.editing?.antiBot?.requireAvatar ?? true,
  requireUsername: props.editing?.antiBot?.requireUsername ?? false,
  requirePremium: props.editing?.antiBot?.requirePremium ?? false,
  allowedLanguages: props.editing?.antiBot?.allowedLanguages ?? [],
});
const antiBotLangsText = ref((props.editing?.antiBot?.allowedLanguages ?? []).join(", "));
const seasonDays = ref(props.editing?.seasonDays ?? 60);
const tickIntervalMinutes = ref(props.editing?.tickIntervalMinutes ?? 180);
const nightPause = ref(props.editing?.nightPause ?? true);

const mapConfig = ref<MapConfig>(
  props.editing?.mapConfig
    ? { ...props.editing.mapConfig }
    : {
        seed: Math.floor(Math.random() * 900000) + 100000,
        provinces: 100,
        waterMode: "archipelago",
        islandness: 45,
        rivers: 35,
        hills: 40,
      },
);

const preview = ref<WorldMap | undefined>(props.editing?.map);
const stats = ref<MapStats | undefined>(props.editing?.mapStats);
const generating = ref(false);
const saving = ref(false);
const error = ref("");

const waterModes: { id: WaterMode; label: string; hint: string }[] = [
  { id: "landlocked", label: "Без моря", hint: "Единая суша и реки" },
  { id: "continent", label: "Материк", hint: "Большая земля + берега" },
  { id: "archipelago", label: "Архипелаг", hint: "Острова и проливы" },
  { id: "islands", label: "Острова", hint: "Много мелких островов" },
];

const provincePresets = [40, 80, 120, 200, 320];
const tickPresets = [
  { label: "Классика", meta: "3 ч", minutes: 180, night: true },
  { label: "Ускоренная", meta: "1 ч", minutes: 60, night: true },
  { label: "Быстрая", meta: "30 мин", minutes: 30, night: false },
  { label: "Блиц", meta: "5 мин", minutes: 5, night: false },
];

let previewTimer = 0;
async function loadPreview() {
  generating.value = true;
  error.value = "";
  try {
    const res = await previewMap(mapConfig.value);
    mapConfig.value.seed = res.config.seed;
    preview.value = res.map;
    stats.value = res.stats;
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось сгенерировать карту.";
  } finally {
    generating.value = false;
  }
}

function schedulePreview() {
  clearTimeout(previewTimer);
  previewTimer = window.setTimeout(loadPreview, 220);
}

function rerollSeed() {
  mapConfig.value.seed = Math.floor(Math.random() * 9000000) + 100000;
  loadPreview();
}

function applyTickPreset(minutes: number, night: boolean) {
  tickIntervalMinutes.value = minutes;
  nightPause.value = night;
}

watch(
  () => [
    mapConfig.value.provinces,
    mapConfig.value.waterMode,
    mapConfig.value.islandness,
    mapConfig.value.rivers,
    mapConfig.value.hills,
  ],
  schedulePreview,
);

onMounted(() => {
  if (!preview.value) {
    loadPreview();
  }
});

async function submit() {
  const trimmed = name.value.trim();
  if (trimmed.length < 2 || trimmed.length > 64) {
    error.value = "Введите название комнаты (от 2 до 64 символов).";
    return;
  }
  if (tickIntervalMinutes.value < 1 || tickIntervalMinutes.value > 1440) {
    error.value = "Интервал тика должен быть от 1 до 1440 минут.";
    return;
  }
  saving.value = true;
  error.value = "";
  const safeMax = Math.max(2, Math.min(64, Math.round(Number(maxPlayers.value) || 12)));
  const safeBots = Math.max(
    0,
    Math.min(12, Math.min(Math.round(Number(botsCount.value) || 0), safeMax - 1)),
  );
  const safeDays = Math.max(5, Math.min(365, Math.round(Number(seasonDays.value) || 60)));
  const safeTick = Math.max(1, Math.min(1440, Math.round(Number(tickIntervalMinutes.value) || 180)));
  const payload: RoomConfigInput = {
    name: trimmed,
    visibility: visibility.value,
    maxPlayers: safeMax,
    botsCount: safeBots,
    allowLateJoin: allowLateJoin.value,
    seasonDays: safeDays,
    tickIntervalMinutes: safeTick,
    nightPause: nightPause.value,
    mapConfig: { ...mapConfig.value },
    antiBot: antiBot.value.enabled
      ? {
          ...antiBot.value,
          allowedLanguages: antiBotLangsText.value
            .split(/[\s,;]+/)
            .map((s) => s.trim().toLowerCase())
            .filter(Boolean),
        }
      : {
          enabled: false,
          requireTelegram: false,
          requireAvatar: false,
          requireUsername: false,
          requirePremium: false,
          allowedLanguages: [],
        },
  };
  try {
    if (props.editing) {
      await updateRoom(props.editing.code, payload);
      emit("updated");
    } else {
      const res = await createRoom(payload);
      emit("created", res.code);
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось сохранить комнату.";
  } finally {
    saving.value = false;
  }
}
</script>
<template>
  <div class="creator-shell">
    <div class="creator-bar">
      <div class="bar-left">
        <button
          type="button"
          class="bar-back"
          :aria-label="editing ? 'Назад в лобби' : 'К списку комнат'"
          @click="emit('back')"
        >
          <ArrowLeft :size="16" />
          <span class="bar-back-label">{{ editing ? "В лобби" : "Комнаты" }}</span>
        </button>
        <span class="bar-sep" aria-hidden="true" />
        <BrandMark :size="24" />
        <h1>{{ editing ? "Настройки комнаты" : "Новая комната" }}</h1>
      </div>
    </div>

    <div class="creator-grid">
      <form class="creator-form" @submit.prevent="submit">
        <p v-if="error" class="form-error" role="alert">{{ error }}</p>

        <section class="card">
          <h2>Комната</h2>
          <label class="field">
            <span>Название</span>
            <input v-model="name" type="text" maxlength="64" placeholder="Название партии" required>
          </label>

          <div class="field">
            <span>Доступ</span>
            <div class="seg">
              <button
                type="button"
                :class="{ active: visibility === 'private' }"
                @click="visibility = 'private'"
              >
                <Lock :size="15" /> Приватная (по ссылке)
              </button>
              <button
                type="button"
                :class="{ active: visibility === 'public' }"
                @click="visibility = 'public'"
              >
                <Globe :size="15" /> Публичная (в списке)
              </button>
            </div>
          </div>

          <div class="row-3">
            <label class="field">
              <span>Игроков</span>
              <input v-model.number="maxPlayers" type="number" min="2" max="64">
            </label>
            <label class="field">
              <span>ИИ-ботов</span>
              <input
                v-model.number="botsCount"
                type="number"
                min="0"
                :max="Math.min(12, Math.max(0, maxPlayers - 1))"
              >
            </label>
            <label class="field">
              <span>Дней сезона</span>
              <input v-model.number="seasonDays" type="number" min="5" max="365">
            </label>
          </div>

          <label class="check-row">
            <input v-model="allowLateJoin" type="checkbox">
            <span>Разрешить вход новым игрокам после старта</span>
          </label>
        </section>

        <section class="card">
          <h2 class="icon-heading"><ShieldCheck :size="17" /> Защита от ботов при входе</h2>
          <label class="check-row">
            <input v-model="antiBot.enabled" type="checkbox">
            <span><b>Включить фильтр для новых участников</b></span>
          </label>
          <template v-if="antiBot.enabled">
            <label class="check-row">
              <input v-model="antiBot.requireTelegram" type="checkbox">
              <span>Только аккаунты Telegram</span>
            </label>
            <label class="check-row">
              <input v-model="antiBot.requireAvatar" type="checkbox">
              <span>Требовать аватарку в Telegram</span>
            </label>
            <label class="check-row">
              <input v-model="antiBot.requireUsername" type="checkbox">
              <span>Требовать <code>@username</code> в Telegram</span>
            </label>
            <label class="check-row">
              <input v-model="antiBot.requirePremium" type="checkbox">
              <span>Только Telegram Premium</span>
            </label>
            <label class="field">
              <span>Разрешённые языки Telegram (необязательно)</span>
              <input v-model="antiBotLangsText" type="text" placeholder="Например: ru, uk, be, kk">
            </label>
          </template>
        </section>

        <section class="card">
          <h2>Скорость игры</h2>
          <div class="tick-grid">
            <button
              v-for="p in tickPresets"
              :key="p.label"
              type="button"
              :class="{ active: tickIntervalMinutes === p.minutes && nightPause === p.night }"
              @click="applyTickPreset(p.minutes, p.night)"
            >
              <strong>{{ p.label }}</strong>
              <small>{{ p.meta }}</small>
            </button>
          </div>
          <div class="row-2">
            <label class="field">
              <span>Свой интервал (минут)</span>
              <input v-model.number="tickIntervalMinutes" type="number" min="1" max="1440">
            </label>
            <label class="check-row align-end">
              <input v-model="nightPause" type="checkbox">
              <span>Ночная пауза (00:00–09:00 МСК)</span>
            </label>
          </div>
        </section>

        <section class="card">
          <div class="card-head">
            <h2>Генератор карты</h2>
            <button type="button" class="mini-btn" :disabled="generating" @click="rerollSeed">
              <Dices :size="15" /> Случайная карта
            </button>
          </div>

          <div class="field">
            <span>Тип карты</span>
            <div class="mode-grid">
              <button
                v-for="m in waterModes"
                :key="m.id"
                type="button"
                :class="{ active: mapConfig.waterMode === m.id }"
                @click="mapConfig.waterMode = m.id"
              >
                <strong>{{ m.label }}</strong>
                <small>{{ m.hint }}</small>
              </button>
            </div>
          </div>

          <div class="field">
            <div class="label-row">
              <span>Количество провинций</span>
              <strong>{{ mapConfig.provinces }}</strong>
            </div>
            <div class="presets">
              <button
                v-for="n in provincePresets"
                :key="n"
                type="button"
                :class="{ active: mapConfig.provinces === n }"
                @click="mapConfig.provinces = n"
              >
                {{ n }}
              </button>
            </div>
            <input v-model.number="mapConfig.provinces" type="range" min="24" max="400" step="2">
          </div>

          <div v-if="mapConfig.waterMode !== 'landlocked'" class="field">
            <div class="label-row">
              <span>Островность</span>
              <strong>{{ mapConfig.islandness }}%</strong>
            </div>
            <input v-model.number="mapConfig.islandness" type="range" min="0" max="100" step="5">
          </div>

          <div class="row-2">
            <div class="field">
              <div class="label-row">
                <span>Реки</span>
                <strong>{{ mapConfig.rivers }}%</strong>
              </div>
              <input v-model.number="mapConfig.rivers" type="range" min="0" max="100" step="5">
            </div>
            <div class="field">
              <div class="label-row">
                <span>Холмы</span>
                <strong>{{ mapConfig.hills }}%</strong>
              </div>
              <input v-model.number="mapConfig.hills" type="range" min="0" max="100" step="5">
            </div>
          </div>

          <div class="seed-row">
            <label class="field">
              <span>Сид карты</span>
              <input
                v-model.number="mapConfig.seed"
                type="number"
                min="1"
                @input="schedulePreview"
                @change="loadPreview"
              >
            </label>
            <button type="button" class="mini-btn" :disabled="generating" @click="rerollSeed">
              <RefreshCw :size="15" /> Новый сид
            </button>
          </div>
        </section>

        <button type="submit" class="primary-cta mobile-submit" :disabled="saving || generating">
          {{ saving ? "Сохраняем…" : editing ? "Сохранить изменения" : "Создать комнату" }}
        </button>
      </form>

      <div class="creator-preview">
        <div class="preview-box">
          <MapPreviewCanvas :map="preview" :water-mode="mapConfig.waterMode" :loading="generating" />
        </div>
        <div v-if="stats" class="stats-bar">
          <div><strong>{{ stats.provinces }}</strong><span>провинций</span></div>
          <div>
            <strong>{{ stats.islands }}</strong
            ><span>{{ stats.islands === 1 ? "материк" : "островов" }}</span>
          </div>
          <div><strong>{{ stats.coast }}</strong><span>побережий</span></div>
          <div><strong>{{ stats.hills }}</strong><span>холмов</span></div>
          <div><strong>{{ stats.rivers }}</strong><span>рек</span></div>
          <div><strong>{{ stats.special }}</strong><span>бонусных</span></div>
        </div>
        <button
          type="button"
          class="primary-cta desktop-submit"
          :disabled="saving || generating"
          @click="submit"
        >
          {{ saving ? "Сохраняем…" : editing ? "Сохранить изменения" : "Создать комнату" }}
        </button>
      </div>
    </div>
  </div>
</template>
<style scoped>
.creator-shell {
  min-height: 100dvh;
  background: linear-gradient(180deg, #ddecef 0%, #f1ece0 260px, #f4efe3 100%);
  color: var(--ink);
  display: flex;
  flex-direction: column;
}
.creator-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  height: 60px;
  padding: 0 clamp(14px, 4vw, 36px);
  background: rgba(248, 245, 236, 0.92);
  backdrop-filter: blur(10px);
  color: var(--ink);
  border-bottom: 1px solid var(--line);
  box-shadow: 0 2px 12px rgba(24, 48, 59, 0.06);
  position: sticky;
  top: 0;
  z-index: 20;
}
.bar-left {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.bar-left :deep(.brand-mark) {
  background: var(--ink);
  border-radius: 8px;
  padding: 3px;
}
.bar-left h1 {
  margin: 0;
  font: 600 clamp(17px, 2.2vw, 21px) / 1.15 var(--serif);
  color: var(--ink);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.bar-back {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 36px;
  min-height: 36px;
  padding: 0 13px;
  border-radius: 999px;
  background: #ece7da;
  border: 1px solid var(--line);
  color: var(--ink);
  font-size: 13px;
  font-weight: 600;
  white-space: nowrap;
  flex-shrink: 0;
}
.bar-back:hover {
  background: #faf7f0;
}
.bar-sep {
  width: 1px;
  height: 20px;
  background: var(--line);
  flex-shrink: 0;
}
.icon-heading {
  display: flex;
  align-items: center;
  gap: 7px;
}
.creator-grid {
  width: 100%;
  max-width: 1280px;
  margin: 0 auto;
  padding: 20px clamp(14px, 3vw, 36px) 40px;
  display: grid;
  grid-template-columns: minmax(340px, 460px) minmax(0, 1fr);
  gap: 24px;
  align-items: start;
}
.creator-form {
  margin-top: 0;
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.card {
  background: var(--pill);
  border: 1px solid var(--line);
  border-radius: var(--r-md);
  padding: 15px 16px;
  box-shadow: 0 2px 10px rgba(24, 48, 59, 0.05);
  display: flex;
  flex-direction: column;
  gap: 11px;
}
.card h2 {
  margin: 0;
  font: 600 17px / 1.25 var(--serif);
}
.card-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 13px;
}
.field > span,
.label-row {
  display: flex;
  justify-content: space-between;
  color: var(--muted);
  font-weight: 500;
}
.label-row strong {
  color: var(--ink);
  font-size: 13.5px;
  font-weight: 600;
  line-height: 1.2;
  font-variant-numeric: tabular-nums;
}
input[type="text"],
input[type="number"] {
  padding: 8px 12px;
  min-height: 40px;
  margin-top: 0;
  border-radius: 9px;
  border: 1px solid var(--line);
  background: #fffdf8;
  color: var(--ink);
  font-size: 14px;
  font-variant-numeric: tabular-nums;
  width: 100%;
}
input[type="text"]:focus,
input[type="number"]:focus {
  border-color: var(--ink);
}
input[type="range"] {
  width: 100%;
  accent-color: #154d5c;
}
.row-2 {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 12px;
}
.row-3 {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 10px;
  align-items: end;
}
.seg {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}
.seg button,
.presets button,
.mode-grid button {
  padding: 8px 12px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--paper);
  color: var(--ink);
  font-size: 13px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  transition:
    background 0.15s cubic-bezier(0.2, 0.8, 0.2, 1),
    border-color 0.15s;
}
.seg button.active,
.presets button.active,
.mode-grid button.active,
.tick-grid button.active {
  background: var(--ink);
  color: var(--paper);
  border-color: var(--ink);
}
.presets {
  display: grid;
  grid-template-columns: repeat(5, minmax(0, 1fr));
  gap: 6px;
}
.tick-grid {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 8px;
}
.tick-grid button {
  padding: 9px 12px;
  min-height: 44px;
  border-radius: var(--r-sm);
  border: 1px solid var(--line);
  background: var(--paper);
  color: var(--ink);
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  transition:
    background 0.14s,
    border-color 0.14s;
}
.tick-grid button strong {
  font-size: 13.5px;
  font-weight: 600;
  line-height: 1.2;
}
.tick-grid button small {
  display: inline;
  margin-top: 0;
  font-size: 12px;
  color: var(--muted);
  font-variant-numeric: tabular-nums;
  white-space: nowrap;
}
.tick-grid button.active small,
.mode-grid button.active small {
  color: rgba(246, 242, 231, 0.84);
}
.mode-grid {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 8px;
}
.mode-grid button {
  flex-direction: column;
  align-items: flex-start;
  text-align: left;
  padding: 10px 12px;
  gap: 3px;
}
.mode-grid button strong {
  font-size: 13.5px;
  font-weight: 600;
  line-height: 1.2;
}
.mode-grid button small {
  margin-top: 0;
  font-size: 12px;
  font-weight: 400;
  color: var(--muted);
  line-height: 1.25;
}
.check-row {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13px;
  cursor: pointer;
}
.align-end {
  align-self: end;
  padding-bottom: 8px;
}
.seed-row {
  display: grid;
  grid-template-columns: 1fr auto;
  gap: 10px;
  align-items: end;
}
.mini-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 8px 12px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--paper);
  color: var(--ink);
  font-size: 13px;
  font-weight: 550;
}
.primary-cta {
  width: 100%;
  padding: 13px 20px;
  min-height: 46px;
  border-radius: 12px;
  border: none;
  background: var(--ink);
  color: var(--paper);
  font-size: 15px;
  font-weight: 600;
  box-shadow: var(--shadow-pill);
  transition:
    background 0.15s cubic-bezier(0.2, 0.8, 0.2, 1),
    transform 0.1s;
}
.mobile-submit {
  display: none;
}
.desktop-submit {
  display: inline-flex;
}
.primary-cta:hover:not(:disabled) {
  background: #174959;
}
.primary-cta:active:not(:disabled) {
  transform: scale(0.985);
}
.primary-cta:disabled {
  opacity: 0.6;
}
.form-error {
  margin: 0;
  padding: 10px 12px;
  border-radius: 8px;
  background: #f9e2df;
  color: #8f261b;
  font-size: 14px;
}
.creator-preview {
  position: sticky;
  top: 78px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.preview-box {
  height: clamp(360px, 64dvh, 620px);
}
.stats-bar {
  display: grid;
  grid-template-columns: repeat(6, minmax(0, 1fr));
  gap: 8px;
  background: var(--pill);
  border: 1px solid var(--line);
  border-radius: var(--r-md);
  padding: 12px;
  box-shadow: 0 2px 10px rgba(24, 48, 59, 0.05);
}
.stats-bar div {
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 2px;
}
.stats-bar strong {
  font-family: var(--serif);
  font-size: 19px;
  font-weight: 600;
  line-height: 1.2;
  font-variant-numeric: tabular-nums;
}
.stats-bar span {
  font-size: 11.5px;
  color: var(--muted);
}
@media (max-width: 960px) {
  .creator-grid {
    grid-template-columns: 1fr;
    gap: 14px;
    padding: 14px 14px 36px;
  }
  .creator-preview {
    position: static;
    order: -1;
  }
  .desktop-submit {
    display: none;
  }
  .mobile-submit {
    display: inline-flex;
  }
  .preview-box {
    height: 300px;
  }
  .stats-bar {
    grid-template-columns: repeat(3, minmax(0, 1fr));
    gap: 10px 8px;
  }
}
@media (max-width: 520px) {
  .bar-back-label,
  .bar-sep {
    display: none;
  }
  .bar-back {
    width: 34px;
    padding: 0;
  }
  .preview-box {
    height: 290px;
  }
}
</style>
