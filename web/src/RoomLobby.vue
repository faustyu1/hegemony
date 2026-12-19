<script setup lang="ts">
import {
  ArrowLeft,
  Check,
  Clock,
  Copy,
  Crown,
  Globe,
  Lock,
  LogOut,
  Play,
  Sliders,
  Trash2,
  Users,
  UserX,
} from "@lucide/vue";
import { onMounted, onUnmounted, ref } from "vue";
import {
  deleteRoom,
  fetchRoomDetail,
  formatTickInterval,
  joinRoom,
  kickRoomMember,
  leaveRoom,
  type RoomDetail,
  roomInviteUrl,
  startRoom,
} from "./api";
import BrandMark from "./BrandMark.vue";
import MapPreviewCanvas from "./MapPreviewCanvas.vue";
import RoomCreator from "./RoomCreator.vue";
import GameDialog from "./ui/GameDialog.vue";

const props = defineProps<{
  code: string;
}>();

const emit = defineEmits<{
  back: [];
  started: [code: string];
  openProfile: [actorId: number];
}>();

const room = ref<RoomDetail>();
const loading = ref(true);
const busy = ref(false);
const error = ref("");
const copied = ref(false);
const editing = ref(false);
const confirmDelete = ref(false);

const waterLabels: Record<string, string> = {
  landlocked: "Без моря",
  continent: "Материк",
  archipelago: "Архипелаг",
  islands: "Острова",
};

let ws: WebSocket | undefined;
let reconnectTimer = 0;

async function refresh() {
  try {
    const data = await fetchRoomDetail(props.code);
    room.value = data;
    error.value = "";
    if (data.status === "running" || data.status === "finished") {
      emit("started", data.code);
    }
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось загрузить комнату.";
  } finally {
    loading.value = false;
  }
}

function connect() {
  const proto = location.protocol === "https:" ? "wss:" : "ws:";
  ws = new WebSocket(`${proto}//${location.host}/api/v1/rooms/${encodeURIComponent(props.code)}/live`);
  ws.onmessage = () => {
    refresh();
  };
  ws.onclose = () => {
    reconnectTimer = window.setTimeout(connect, 2500);
  };
}

async function copyLink() {
  try {
    await navigator.clipboard.writeText(roomInviteUrl(props.code));
    copied.value = true;
    window.setTimeout(() => {
      copied.value = false;
    }, 2000);
  } catch {
    error.value = "Не удалось скопировать ссылку.";
  }
}

async function join() {
  busy.value = true;
  error.value = "";
  try {
    await joinRoom(props.code);
    await refresh();
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось вступить.";
  } finally {
    busy.value = false;
  }
}

async function leave() {
  busy.value = true;
  error.value = "";
  try {
    await leaveRoom(props.code);
    emit("back");
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось выйти из комнаты.";
  } finally {
    busy.value = false;
  }
}

async function kick(actor: number) {
  busy.value = true;
  error.value = "";
  try {
    await kickRoomMember(props.code, actor);
    await refresh();
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось исключить игрока.";
  } finally {
    busy.value = false;
  }
}

async function startGame() {
  busy.value = true;
  error.value = "";
  try {
    await startRoom(props.code);
    emit("started", props.code);
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось начать игру.";
  } finally {
    busy.value = false;
  }
}

async function removeRoom() {
  busy.value = true;
  try {
    await deleteRoom(props.code);
    confirmDelete.value = false;
    emit("back");
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось удалить комнату.";
  } finally {
    busy.value = false;
  }
}

onMounted(async () => {
  await refresh();
  connect();
});

onUnmounted(() => {
  clearTimeout(reconnectTimer);
  ws?.close();
});
</script>
<template>
  <RoomCreator
    v-if="editing && room"
    :editing="room"
    @back="editing = false"
    @updated="
      editing = false;
      refresh();
    "
  />
  <div v-else class="lobby-shell">
    <div class="lobby-bar">
      <div class="bar-left">
        <button type="button" class="bar-back" aria-label="К списку комнат" @click="emit('back')">
          <ArrowLeft :size="16" />
          <span class="bar-back-label">Комнаты</span>
        </button>
        <span class="bar-sep" aria-hidden="true" />
        <BrandMark :size="24" />
        <div v-if="room" class="title-block">
          <h1>{{ room.name }}</h1>
          <span class="pill">
            <Lock v-if="room.visibility === 'private'" :size="12" />
            <Globe v-else :size="12" />
            <span>{{ room.visibility === "private" ? "Приватная" : "Публичная" }}</span>
          </span>
        </div>
      </div>
      <div class="top-actions">
        <button type="button" class="copy-btn" @click="copyLink">
          <Check v-if="copied" :size="15" />
          <Copy v-else :size="15" />
          <span class="copy-label">{{ copied ? "Скопировано" : "Пригласить" }}</span>
        </button>
      </div>
    </div>

    <div class="lobby-body">
      <p v-if="error" class="alert" role="alert">{{ error }}</p>
      <p v-else-if="loading" class="muted">Загрузка комнаты…</p>

      <div v-else-if="room" class="lobby-grid">
        <section class="map-col">
          <div class="preview-wrap">
            <MapPreviewCanvas :map="room.map" :water-mode="room.mapConfig.waterMode" />
          </div>
          <div class="rules-strip">
            <div>
              <span>Карта</span>
              <strong>{{ room.mapConfig.provinces }} пров.</strong>
              <small>{{ waterLabels[room.mapConfig.waterMode] ?? "Архипелаг" }}</small>
            </div>
            <div>
              <span><Clock :size="12" /> Темп</span>
              <strong>{{ formatTickInterval(room.tickIntervalMinutes, room.nightPause) }}</strong>
            </div>
            <div>
              <span>Сезон</span>
              <strong>{{ room.seasonDays }} дней</strong>
            </div>
            <div>
              <span>Вход после старта</span>
              <strong>{{ room.allowLateJoin ? "Разрешён" : "Закрыт" }}</strong>
            </div>
          </div>
        </section>

        <div class="side-col">
          <div class="panel">
            <div class="panel-head">
              <h2><Users :size="17" /> Участники</h2>
              <span class="count">{{ room.members.length }} / {{ room.maxPlayers }}</span>
            </div>
            <ul class="member-list">
              <li v-for="m in room.members" :key="m.actor">
                <button type="button" class="member-name" @click="emit('openProfile', m.actor)">
                  <Crown v-if="m.role === 'host'" :size="15" class="host-icon" />
                  <span>{{ m.name }}</span>
                </button>
                <button
                  v-if="room.isHost && m.role !== 'host'"
                  type="button"
                  class="kick-btn"
                  title="Исключить"
                  aria-label="Исключить участника"
                  :disabled="busy"
                  @click="kick(m.actor)"
                >
                  <UserX :size="15" />
                </button>
              </li>
            </ul>
            <p v-if="(room.botsCount ?? 0) > 0" class="bots-note">
              При старте присоединятся ИИ-боты: {{ room.botsCount }}
            </p>
          </div>

          <div class="panel actions-panel">
            <template v-if="!room.isMember">
              <button type="button" class="primary-btn" :disabled="busy" @click="join">
                Вступить в комнату
              </button>
            </template>
            <template v-else-if="room.isHost">
              <button type="button" class="primary-btn" :disabled="busy" @click="startGame">
                <Play :size="16" /> {{ busy ? "Запускаем мир…" : "Начать игру" }}
              </button>
              <button type="button" class="secondary-btn" :disabled="busy" @click="editing = true">
                <Sliders :size="15" /> Настройки и карта
              </button>
              <button type="button" class="danger-btn" :disabled="busy" @click="confirmDelete = true">
                <Trash2 :size="15" /> Удалить комнату
              </button>
            </template>
            <template v-else>
              <p class="wait-note">
                Ждём, пока хост ({{ room.hostName }}) запустит игру. Экран обновится сам.
              </p>
              <button type="button" class="secondary-btn" :disabled="busy" @click="leave">
                <LogOut :size="15" /> Покинуть лобби
              </button>
            </template>
          </div>
        </div>
      </div>
    </div>

    <GameDialog
      v-if="confirmDelete && room"
      title="Удалить комнату"
      :busy="busy"
      @close="confirmDelete = false"
    >
      <form class="manage-form" @submit.prevent="removeRoom">
        <p>Удалить комнату <strong>«{{ room.name }}»</strong>? Это действие нельзя отменить.</p>
        <button type="submit" class="destructive" :disabled="busy">Удалить комнату</button>
      </form>
    </GameDialog>
  </div>
</template>
<style scoped>
.lobby-shell {
  min-height: 100dvh;
  background: linear-gradient(180deg, #ddecef 0%, #f1ece0 260px, #f4efe3 100%);
  color: var(--ink);
  display: flex;
  flex-direction: column;
}
.lobby-bar {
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
  flex: 1;
}
.bar-left :deep(.brand-mark) {
  background: var(--ink);
  border-radius: 8px;
  padding: 3px;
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
.title-block {
  display: flex;
  align-items: center;
  gap: 10px;
  min-width: 0;
}
.title-block h1 {
  margin: 0;
  font: 600 clamp(17px, 2.2vw, 21px) / 1.15 var(--serif);
  color: var(--ink);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 9px;
  border-radius: 999px;
  background: #ece7da;
  border: 1px solid var(--line);
  color: var(--muted);
  font-size: 12px;
  font-weight: 600;
  white-space: nowrap;
  flex-shrink: 0;
}
.copy-btn {
  display: inline-flex;
  align-items: center;
  gap: 7px;
  height: 38px;
  min-height: 38px;
  padding: 0 15px;
  border-radius: 999px;
  border: none;
  background: var(--ink);
  color: var(--paper);
  font-weight: 600;
  font-size: 13px;
  white-space: nowrap;
}
.lobby-body {
  width: 100%;
  max-width: 1280px;
  margin: 0 auto;
  padding: 20px clamp(14px, 3vw, 36px) 40px;
}
.bots-note {
  margin: 10px 0 0;
  font-size: 12.5px;
  color: var(--muted);
}
.rules-strip small {
  font-size: 12px;
  color: var(--muted);
}
.lobby-grid {
  display: grid;
  grid-template-columns: minmax(0, 1fr) minmax(300px, 372px);
  gap: 24px;
  align-items: start;
}
.map-col {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.preview-wrap {
  height: clamp(360px, 64dvh, 660px);
}
.rules-strip {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 12px;
  padding: 12px 16px;
  border-radius: 12px;
  background: #fffdf7;
  border: 1px solid var(--line);
}
.rules-strip div {
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.rules-strip span {
  font-size: 12px;
  color: var(--muted);
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
.rules-strip strong {
  display: block;
  font-size: 14px;
  font-weight: 600;
  line-height: 1.3;
  font-variant-numeric: tabular-nums;
}
.side-col {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
.panel {
  background: #fffdf7;
  border: 1px solid var(--line);
  border-radius: 12px;
  padding: 16px;
}
.panel-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  margin-bottom: 12px;
}
.panel-head h2 {
  margin: 0;
  font: 600 17px / 1.2 var(--serif);
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
.count {
  font-size: 13px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
  color: var(--muted);
}
.member-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.member-list li {
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 8px 12px;
  border-radius: 8px;
  background: var(--paper);
}
.member-name {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font-weight: 500;
  padding: 0;
  min-height: 28px;
  text-align: left;
}
.host-icon {
  color: #c28516;
}
.kick-btn {
  padding: 4px;
  min-height: 32px;
  min-width: 32px;
  border: none;
  background: transparent;
  color: #9e3223;
  border-radius: 6px;
}
.kick-btn:hover {
  background: #f9e2df;
}
.actions-panel {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.primary-btn,
.secondary-btn,
.danger-btn {
  width: 100%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 0 16px;
  border-radius: 8px;
  font-weight: 600;
  font-size: 14px;
}
.primary-btn {
  border: none;
  background: var(--ink);
  color: var(--paper);
}
.secondary-btn {
  border: 1px solid var(--line);
  background: var(--paper);
  color: var(--ink);
}
.danger-btn {
  border: 1px solid #e2b4ae;
  background: #fdf2f0;
  color: #9e3223;
}
.wait-note {
  margin: 0;
  font-size: 14px;
  color: var(--muted);
  line-height: 1.45;
}
.invite-box {
  padding: 12px 14px;
  border-radius: 10px;
  background: #f3eedc;
  border: 1px dashed var(--line);
  display: flex;
  flex-direction: column;
  gap: 5px;
}
.invite-box span {
  font-size: 12px;
  color: var(--muted);
}
.invite-box code {
  font-size: 12px;
  word-break: break-all;
}
.alert {
  padding: 10px 14px;
  border-radius: 8px;
  background: #f9e2df;
  color: #8f261b;
}
.muted {
  color: var(--muted);
}
@media (max-width: 900px) {
  .lobby-grid {
    grid-template-columns: 1fr;
  }
  .rules-strip {
    grid-template-columns: 1fr 1fr;
  }
  .preview-wrap {
    height: 320px;
  }
}
@media (max-width: 580px) {
  .bar-back-label,
  .bar-sep,
  .pill,
  .copy-label {
    display: none;
  }
  .bar-back,
  .copy-btn {
    width: 34px;
    padding: 0;
  }
  .lobby-body {
    padding: 14px 14px 36px;
  }
}
</style>
