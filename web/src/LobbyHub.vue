<script setup lang="ts">
import {
  ArrowRight,
  BookOpen,
  Clock,
  Crown,
  Globe,
  Link2,
  Lock,
  LogOut,
  Plus,
  RefreshCw,
  Users,
} from "@lucide/vue";
import { computed, onMounted, ref } from "vue";
import {
  fetchRoomPreview,
  fetchRooms,
  formatTickInterval,
  joinRoom,
  type MeProfile,
  type RoomSummary,
} from "./api";

const props = defineProps<{
  me: MeProfile;
  inviteRoomCode?: string;
}>();

const emit = defineEmits<{
  openRoom: [room: { code: string; status: string }];
  create: [];
  wiki: [];
  logout: [];
  clearInvite: [];
}>();

const myRooms = ref<RoomSummary[]>([]);
const publicRooms = ref<RoomSummary[]>([]);
const maxActive = ref(5);
const loading = ref(true);
const error = ref("");
const joinInput = ref("");
const invitePreview = ref<RoomSummary>();
const joining = ref(false);

const waterLabels: Record<string, string> = {
  landlocked: "Без моря",
  continent: "Материк",
  archipelago: "Архипелаг",
  islands: "Острова",
};

const activeCount = computed(
  () => myRooms.value.filter((r) => r.status === "lobby" || r.status === "running").length,
);

async function load() {
  loading.value = true;
  error.value = "";
  try {
    const data = await fetchRooms();
    myRooms.value = data.myRooms;
    publicRooms.value = data.publicRooms;
    maxActive.value = data.maxActive;
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось загрузить список комнат.";
  } finally {
    loading.value = false;
  }
}

async function checkInvite() {
  if (!props.inviteRoomCode) return;
  try {
    const preview = await fetchRoomPreview(props.inviteRoomCode);
    if (preview.isMember) {
      emit("clearInvite");
      emit("openRoom", { code: preview.code, status: preview.status });
      return;
    }
    invitePreview.value = preview;
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Комната по ссылке не найдена.";
    emit("clearInvite");
  }
}

function parseCode(raw: string): string {
  const trimmed = raw.trim();
  try {
    const u = new URL(trimmed);
    const q = u.searchParams.get("room");
    if (q) return q.trim().toLowerCase();
  } catch {
    // Plain code
  }
  return trimmed.toLowerCase().replace(/[^a-z0-9]/g, "");
}

async function enterByCode() {
  const code = parseCode(joinInput.value);
  if (!code) return;
  joining.value = true;
  error.value = "";
  try {
    const preview = await fetchRoomPreview(code);
    if (preview.isMember) {
      emit("openRoom", { code: preview.code, status: preview.status });
    } else {
      invitePreview.value = preview;
    }
    joinInput.value = "";
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Комната не найдена.";
  } finally {
    joining.value = false;
  }
}

async function acceptJoin(code: string) {
  joining.value = true;
  error.value = "";
  try {
    const res = await joinRoom(code);
    invitePreview.value = undefined;
    emit("clearInvite");
    emit("openRoom", { code: res.code, status: res.status });
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось вступить в комнату.";
  } finally {
    joining.value = false;
  }
}

onMounted(async () => {
  await Promise.all([load(), checkInvite()]);
});
</script>
<template>
  <div class="hub-shell">
    <div class="hub-bar">
      <div class="brand">
        <Crown :size="22" class="brand-icon" />
        <span>Гегемония</span>
      </div>
      <div class="hub-right">
        <span class="player-pill">{{ me.displayName }}</span>
        <button type="button" class="ghost-btn" @click="emit('wiki')">
          <BookOpen :size="16" /> Вики
        </button>
        <button v-if="me.webSession" type="button" class="ghost-btn" @click="emit('logout')">
          <LogOut :size="16" /> Выйти
        </button>
      </div>
    </div>

    <div class="hub-main">
      <div v-if="invitePreview" class="invite-banner">
        <div class="invite-body">
          <span class="eyebrow">Приглашение в комнату</span>
          <h2>{{ invitePreview.name }}</h2>
          <p>
            Хост: <strong>{{ invitePreview.hostName }}</strong> ·
            {{ invitePreview.playersCount }}/{{ invitePreview.maxPlayers }} игроков ·
            {{ invitePreview.mapConfig.provinces }} провинций ({{
              waterLabels[invitePreview.mapConfig.waterMode]
            }}) ·
            {{ formatTickInterval(invitePreview.tickIntervalMinutes, invitePreview.nightPause) }}
          </p>
        </div>
        <div class="invite-actions">
          <button
            type="button"
            class="primary-btn"
            :disabled="joining"
            @click="acceptJoin(invitePreview.code)"
          >
            {{ joining ? "Вступаем…" : "Вступить в комнату" }}
          </button>
          <button
            type="button"
            class="ghost-btn"
            @click="
              invitePreview = undefined;
              emit('clearInvite');
            "
          >
            Отмена
          </button>
        </div>
      </div>

      <section class="hero-actions">
        <button
          type="button"
          class="create-btn"
          :disabled="activeCount >= maxActive"
          @click="emit('create')"
        >
          <Plus :size="18" /> Создать комнату
        </button>
        <form class="code-form" @submit.prevent="enterByCode">
          <Link2 :size="16" class="code-icon" />
          <input v-model="joinInput" type="text" placeholder="Код или ссылка на комнату">
          <button type="submit" :disabled="joining || !joinInput.trim()">Найти</button>
        </form>
        <button type="button" class="ghost-btn" :disabled="loading" @click="load">
          <RefreshCw :size="16" /> Обновить
        </button>
      </section>

      <p v-if="error" class="alert" role="alert">{{ error }}</p>

      <section class="section">
        <div class="section-head">
          <h2>Мои комнаты</h2>
          <span class="quota">{{ activeCount }} / {{ maxActive }} активных</span>
        </div>
        <p v-if="!loading && !myRooms.length" class="empty">
          У вас пока нет комнат. Создайте новую комнату с собственной картой или вступите в публичную
          ниже.
        </p>
        <div v-else class="room-grid">
          <article v-for="r in myRooms" :key="r.code" class="room-card">
            <div class="card-top">
              <strong>{{ r.name }}</strong>
              <span class="status-badge" :class="r.status">
                {{
                  r.status === "lobby"
                    ? "Ожидание"
                    : r.status === "running"
                      ? `День ${r.tick}`
                      : "Завершена"
                }}
              </span>
            </div>
            <div class="meta-row">
              <span>
                <Lock v-if="r.visibility === 'private'" :size="13" />
                <Globe v-else :size="13" />
                {{ r.visibility === "private" ? "Приватная" : "Публичная" }}
              </span>
              <span><Users :size="13" /> {{ r.playersCount }}/{{ r.maxPlayers }}</span>
              <span>{{ r.mapConfig.provinces }} пров. · {{ waterLabels[r.mapConfig.waterMode] }}</span>
            </div>
            <div class="meta-row">
              <span
                ><Clock :size="13" /> {{ formatTickInterval(r.tickIntervalMinutes, r.nightPause) }}</span
              >
            </div>
            <button
              type="button"
              class="open-btn"
              @click="emit('openRoom', { code: r.code, status: r.status })"
            >
              Открыть <ArrowRight :size="15" />
            </button>
          </article>
        </div>
      </section>

      <section class="section">
        <div class="section-head">
          <h2>Публичные лобби</h2>
          <span class="quota">{{ publicRooms.length }} доступно</span>
        </div>
        <p v-if="!loading && !publicRooms.length" class="empty">
          Открытых публичных комнат пока нет. Создайте первую или перейдите по ссылке-приглашению.
        </p>
        <div v-else class="room-grid">
          <article v-for="r in publicRooms" :key="r.code" class="room-card">
            <div class="card-top">
              <strong>{{ r.name }}</strong>
              <span class="status-badge" :class="r.status">
                {{ r.status === "lobby" ? "Набор" : `Идёт · День ${r.tick}` }}
              </span>
            </div>
            <div class="meta-row">
              <span>Хост: {{ r.hostName }}</span>
              <span><Users :size="13" /> {{ r.playersCount }}/{{ r.maxPlayers }}</span>
            </div>
            <div class="meta-row">
              <span>{{ r.mapConfig.provinces }} пров. · {{ waterLabels[r.mapConfig.waterMode] }}</span>
              <span
                ><Clock :size="13" /> {{ formatTickInterval(r.tickIntervalMinutes, r.nightPause) }}</span
              >
            </div>
            <button
              v-if="r.isMember"
              type="button"
              class="open-btn"
              @click="emit('openRoom', { code: r.code, status: r.status })"
            >
              Открыть <ArrowRight :size="15" />
            </button>
            <button
              v-else
              type="button"
              class="join-btn"
              :disabled="joining || r.playersCount >= r.maxPlayers"
              @click="acceptJoin(r.code)"
            >
              {{ r.playersCount >= r.maxPlayers ? "Мест нет" : "Вступить" }}
            </button>
          </article>
        </div>
      </section>
    </div>
  </div>
</template>
<style scoped>
.hub-shell {
  min-height: 100dvh;
  background: var(--paper);
  color: var(--ink);
}
.hub-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px clamp(16px, 4vw, 40px);
  background: var(--ink);
  color: var(--paper);
  border-bottom: 1px solid rgba(255, 255, 255, 0.12);
}
.brand {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  font: 600 22px / 1 var(--serif);
}
.brand-icon {
  color: var(--gold);
}
.hub-right {
  display: flex;
  align-items: center;
  gap: 12px;
}
.player-pill {
  font-size: 13px;
  font-weight: 500;
  color: rgba(250, 248, 239, 0.82);
}
.hub-bar .ghost-btn {
  background: rgba(255, 255, 255, 0.1);
  color: var(--paper);
  border-color: rgba(255, 255, 255, 0.2);
}
.hub-main {
  max-width: 1120px;
  margin: 0 auto;
  padding: 24px clamp(16px, 4vw, 40px) 48px;
  display: flex;
  flex-direction: column;
  gap: 28px;
}
.invite-banner {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  padding: 20px;
  border-radius: 12px;
  background: var(--ink);
  color: var(--paper);
  border: 1px solid rgba(244, 201, 104, 0.4);
}
.invite-banner .eyebrow {
  font-size: 12px;
  color: var(--gold);
  font-weight: 500;
}
.invite-banner h2 {
  margin: 4px 0 8px;
  font: 600 22px / 1.25 var(--serif);
}
.invite-banner p {
  margin: 0;
  font-size: 14px;
  font-variant-numeric: tabular-nums;
  color: rgba(250, 248, 239, 0.88);
}
.invite-actions {
  display: flex;
  gap: 8px;
}
.invite-banner .primary-btn {
  padding: 8px 16px;
  border-radius: 8px;
  border: none;
  background: var(--gold);
  color: var(--ink);
  font-weight: 600;
}
.invite-banner .ghost-btn {
  background: transparent;
  color: var(--paper);
  border-color: rgba(255, 255, 255, 0.28);
}
.hero-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
  align-items: center;
}
.create-btn {
  height: 44px;
  min-height: 44px;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 0 16px;
  border-radius: 8px;
  border: 1px solid var(--ink);
  background: var(--ink);
  color: var(--paper);
  font-weight: 600;
  font-size: 14px;
  transition:
    background 0.15s cubic-bezier(0.2, 0.8, 0.2, 1),
    transform 0.1s;
}
.create-btn:hover:not(:disabled) {
  background: #174959;
}
.create-btn:active:not(:disabled) {
  transform: scale(0.985);
}
.create-btn:disabled {
  opacity: 0.5;
}
.code-form {
  flex: 1;
  min-width: 240px;
  height: 44px;
  margin-top: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 4px 4px 12px;
  border-radius: 8px;
  background: #fffdf7;
  border: 1px solid var(--line);
}
.code-icon {
  color: var(--muted);
  flex-shrink: 0;
}
.code-form input {
  flex: 1;
  height: 100%;
  min-height: 0;
  padding: 0;
  margin: 0;
  border: none;
  background: transparent;
  color: var(--ink);
  font-size: 14px;
  outline: none;
  min-width: 0;
}
.code-form button {
  height: 34px;
  min-height: 34px;
  padding: 0 14px;
  border-radius: 6px;
  border: none;
  background: #ece5d1;
  color: var(--ink);
  font-size: 13px;
  font-weight: 500;
}
.ghost-btn {
  height: 44px;
  min-height: 44px;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  padding: 0 14px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: #fffdf7;
  color: var(--ink);
  font-weight: 500;
  font-size: 14px;
}
.section {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.section-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
}
.section-head h2 {
  margin: 0;
  font: 600 20px / 1.25 var(--serif);
}
.quota {
  font-size: 13px;
  color: var(--muted);
  font-weight: 500;
  font-variant-numeric: tabular-nums;
}
.empty {
  margin: 0;
  padding: 20px;
  border-radius: 12px;
  background: #fffdf7;
  border: 1px solid var(--line);
  color: var(--muted);
  font-size: 14px;
}
.room-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(292px, 1fr));
  gap: 16px;
}
.room-card {
  background: #fffdf7;
  border: 1px solid var(--line);
  border-radius: 12px;
  padding: 16px;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.card-top {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px;
}
.card-top strong {
  font: 600 17px / 1.3 var(--serif);
}
.status-badge {
  font-size: 12px;
  font-weight: 500;
  font-variant-numeric: tabular-nums;
  padding: 4px 8px;
  border-radius: 6px;
  white-space: nowrap;
}
.status-badge.lobby {
  background: #f3e8c8;
  color: #6b490c;
}
.status-badge.running {
  background: #dceddf;
  color: #1a593a;
}
.status-badge.finished {
  background: #e9e4d7;
  color: var(--muted);
}
.meta-row {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 12px;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
  color: var(--muted);
}
.meta-row span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
.open-btn,
.join-btn {
  margin-top: auto;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 0 16px;
  border-radius: 8px;
  font-weight: 600;
  font-size: 14px;
  transition:
    background 0.15s cubic-bezier(0.2, 0.8, 0.2, 1),
    transform 0.1s;
}
.open-btn:active,
.join-btn:active {
  transform: scale(0.985);
}
.open-btn {
  border: 1px solid var(--ink);
  background: var(--ink);
  color: var(--paper);
}
.open-btn:hover {
  background: #174959;
}
.join-btn {
  border: 1px solid #d6a742;
  background: var(--gold);
  color: var(--ink);
}
.alert {
  margin: 0;
  padding: 12px 16px;
  border-radius: 8px;
  background: #f9e2df;
  color: #8f261b;
}
@media (max-width: 640px) {
  .player-pill {
    display: none;
  }
}
</style>
