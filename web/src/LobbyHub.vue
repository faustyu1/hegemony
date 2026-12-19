<script setup lang="ts">
import {
  Activity,
  Ban,
  Bell,
  BellOff,
  BookOpen,
  ChevronDown,
  ChevronUp,
  Clock,
  Download,
  Globe,
  Link2,
  Lock,
  Plus,
  RefreshCw,
  Shield,
  Trash2,
  Upload,
  Users,
  X,
} from "@lucide/vue";
import { computed, onMounted, onUnmounted, ref } from "vue";
import {
  type AdminPlayer,
  banAdminPlayer,
  deleteRoom,
  downloadRoomSave,
  fetchAdminPlayers,
  fetchAdminRooms,
  fetchRoomPreview,
  fetchRooms,
  formatTickInterval,
  importRoomSave,
  joinRoom,
  type MeProfile,
  type RoomSummary,
  type ServerStats,
  updateNotifications,
} from "./api";
import BrandMark from "./BrandMark.vue";
import GameDialog from "./ui/GameDialog.vue";

const props = defineProps<{
  me: MeProfile;
  inviteRoomCode?: string;
}>();

const emit = defineEmits<{
  openRoom: [room: { code: string; status: string }];
  create: [];
  wiki: [];
  openProfile: [actorId: number];
  clearInvite: [];
  toggleNotify: [enabled: boolean];
}>();

const myRooms = ref<RoomSummary[]>([]);
const publicRooms = ref<RoomSummary[]>([]);
const maxActive = ref(5);
const loading = ref(true);
const error = ref("");
const joinInput = ref("");
const invitePreview = ref<RoomSummary>();
const joining = ref(false);
const adminOpen = ref(false);
const adminLoading = ref(false);
const adminPlayers = ref(0);
const adminStats = ref<ServerStats>();
const adminStatsOpen = ref(false);
const adminTab = ref<"rooms" | "players">("rooms");
const adminRooms = ref<RoomSummary[]>([]);
const adminPlayersList = ref<AdminPlayer[]>([]);
const adminPlayerQuery = ref("");
const adminPlayersLoading = ref(false);
const fileInput = ref<HTMLInputElement>();
const importing = ref(false);
const notifyBusy = ref(false);
const avatarBroken = ref(false);
const banTarget = ref<AdminPlayer>();
const banReason = ref("");
const deleteTarget = ref<{ code: string; name: string }>();
const dialogBusy = ref(false);

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape" && adminOpen.value && !banTarget.value && !deleteTarget.value) {
    adminOpen.value = false;
  }
}

onUnmounted(() => {
  window.removeEventListener("keydown", onKey);
});

async function toggleNotify() {
  if (notifyBusy.value) return;
  notifyBusy.value = true;
  try {
    const next = !(props.me.notifyDm ?? true);
    const res = await updateNotifications(next);
    emit("toggleNotify", res.notifyDm);
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось обновить уведомления.";
  } finally {
    notifyBusy.value = false;
  }
}

function formatUptime(sec: number): string {
  const h = Math.floor(sec / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (h >= 24) return `${Math.floor(h / 24)}д ${h % 24}ч`;
  if (h > 0) return `${h}ч ${m}м`;
  return `${m}м`;
}

async function openAdmin() {
  adminOpen.value = true;
  adminLoading.value = true;
  try {
    const data = await fetchAdminRooms();
    adminPlayers.value = data.totalPlayers;
    adminStats.value = data.stats;
    adminRooms.value = data.rooms;
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось загрузить админку.";
  } finally {
    adminLoading.value = false;
  }
}

async function loadAdminPlayers() {
  adminPlayersLoading.value = true;
  try {
    const res = await fetchAdminPlayers(adminPlayerQuery.value);
    adminPlayersList.value = res.items;
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось загрузить список игроков.";
  } finally {
    adminPlayersLoading.value = false;
  }
}

function toggleBan(p: AdminPlayer) {
  banTarget.value = p;
  banReason.value = "";
}

async function confirmBan() {
  const p = banTarget.value;
  if (!p || dialogBusy.value) return;
  dialogBusy.value = true;
  try {
    await banAdminPlayer(p.actor, !p.banned, banReason.value.trim());
    banTarget.value = undefined;
    await loadAdminPlayers();
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось изменить статус бана.";
  } finally {
    dialogBusy.value = false;
  }
}

async function onImportFile(e: Event) {
  const input = e.target as HTMLInputElement;
  const file = input.files?.[0];
  input.value = "";
  if (!file) return;
  importing.value = true;
  error.value = "";
  try {
    const text = await file.text();
    const res = await importRoomSave(text);
    emit("openRoom", { code: res.code, status: res.status });
  } catch (err) {
    error.value = err instanceof Error ? err.message : "Не удалось загрузить сохранение.";
  } finally {
    importing.value = false;
  }
}

function adminDelete(code: string, name: string) {
  deleteTarget.value = { code, name };
}

async function confirmAdminDelete() {
  const target = deleteTarget.value;
  if (!target || dialogBusy.value) return;
  dialogBusy.value = true;
  try {
    await deleteRoom(target.code);
    deleteTarget.value = undefined;
    await Promise.all([openAdmin(), load()]);
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось удалить комнату.";
  } finally {
    dialogBusy.value = false;
  }
}

async function adminExport(code: string) {
  error.value = "";
  try {
    await downloadRoomSave(code);
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось скачать сохранение.";
  }
}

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
  window.addEventListener("keydown", onKey);
  await Promise.all([load(), checkInvite()]);
});
</script>
<template>
  <div class="hub-shell">
    <div class="hub-bar">
      <div class="brand">
        <BrandMark :size="28" />
        <span>Гегемония</span>
      </div>
      <div class="hub-right">
        <div class="hub-dock">
          <button
            v-if="me.hasTelegram || me.botName"
            type="button"
            :disabled="notifyBusy"
            :title="
              (me.notifyDm ?? true) ? 'Уведомления в Telegram: вкл' : 'Уведомления в Telegram: выкл'
            "
            aria-label="Уведомления в Telegram"
            @click="toggleNotify"
          >
            <Bell v-if="me.notifyDm ?? true" :size="16" /><BellOff v-else :size="16" />
          </button>
          <button
            v-if="me.isAdmin"
            type="button"
            class="gold"
            title="Глобальная админка"
            aria-label="Глобальная админка"
            @click="openAdmin"
          >
            <Shield :size="16" />
          </button>
          <button type="button" title="Вики по игре" aria-label="Вики по игре" @click="emit('wiki')">
            <BookOpen :size="16" />
          </button>
        </div>
        <button
          type="button"
          class="player-pill profile-chip"
          title="Открыть свой профиль"
          @click="emit('openProfile', me.actor)"
        >
          <span class="chip-avatar">
            <img
              v-if="me.avatarUrl && !avatarBroken"
              :src="me.avatarUrl"
              alt=""
              class="chip-avatar-img"
              @error="avatarBroken = true"
            >
            <template v-else>{{ (me.displayName.replace(/^@/, "")[0] ?? "?").toUpperCase() }}</template>
          </span>
          <span class="chip-name">{{ me.displayName }}</span>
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
        <div class="hero-primary-group">
          <button
            type="button"
            class="create-btn"
            :disabled="activeCount >= maxActive"
            @click="emit('create')"
          >
            <Plus :size="18" /> Создать комнату
          </button>
          <button
            type="button"
            class="ghost-btn"
            :disabled="importing || activeCount >= maxActive"
            title="Загрузить комнату из файла .hegemony.json"
            @click="fileInput?.click()"
          >
            <Upload :size="16" /> {{ importing ? "Загрузка…" : "Загрузить" }}
          </button>
          <input
            ref="fileInput"
            type="file"
            accept=".json,.hegemony.json,application/json"
            class="hidden-file"
            @change="onImportFile"
          >
        </div>
        <div class="hero-search-group">
          <form class="code-form" @submit.prevent="enterByCode">
            <Link2 :size="16" class="code-icon" />
            <input
              v-model="joinInput"
              type="text"
              autocomplete="off"
              spellcheck="false"
              placeholder="Код или ссылка"
            >
            <button type="submit" :disabled="joining || !joinInput.trim()">Найти</button>
          </form>
          <button
            type="button"
            class="ghost-btn refresh-btn"
            :disabled="loading"
            title="Обновить список"
            aria-label="Обновить список"
            @click="load"
          >
            <RefreshCw :size="16" /><span class="btn-label">Обновить</span>
          </button>
        </div>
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
              <span>{{ r.mapConfig.provinces }} пров.</span>
              <span>{{ waterLabels[r.mapConfig.waterMode] }}</span>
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
              Открыть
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
              <span>{{ r.mapConfig.provinces }} пров.</span>
              <span>{{ waterLabels[r.mapConfig.waterMode] }}</span>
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
              Открыть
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

    <div
      v-if="adminOpen"
      class="admin-backdrop"
      role="dialog"
      aria-modal="true"
      @click.self="adminOpen = false"
      @keydown.esc="adminOpen = false"
    >
      <div class="admin-modal">
        <div class="admin-head">
          <div class="admin-title">
            <Shield :size="20" class="brand-icon" />
            <div>
              <h2>Глобальная админка</h2>
              <p>Игроков: {{ adminPlayers }} · Комнат: {{ adminRooms.length }}</p>
            </div>
          </div>
          <div class="admin-head-actions">
            <a href="/admin" class="admin-classic-link">Аудит и бэкапы</a>
            <button type="button" class="admin-close" aria-label="Закрыть" @click="adminOpen = false">
              <X :size="18" />
            </button>
          </div>
        </div>
        <div class="admin-body">
          <div v-if="adminStats" class="stats-accordion">
            <button
              type="button"
              class="stats-toggle"
              :aria-expanded="adminStatsOpen"
              @click="adminStatsOpen = !adminStatsOpen"
            >
              <span class="stats-toggle-title">
                <Activity :size="16" />
                Ресурсы сервера · {{ adminStats.memoryAllocMb }} МБ RAM ·
                {{ adminStats.roomsRunning }} актив. игр · {{ adminStats.wsClients }} онлайн
              </span>
              <ChevronUp v-if="adminStatsOpen" :size="16" />
              <ChevronDown v-else :size="16" />
            </button>
            <div v-if="adminStatsOpen" class="stats-grid">
              <div class="stat-cell">
                <span>Память Go</span>
                <strong>{{ adminStats.memoryAllocMb }} / {{ adminStats.memorySysMb }} МБ</strong>
              </div>
              <div class="stat-cell">
                <span>База данных</span>
                <strong>{{ adminStats.dbSizeMb }} МБ</strong>
              </div>
              <div class="stat-cell">
                <span>Горутины / WS</span>
                <strong>{{ adminStats.goroutines }} / {{ adminStats.wsClients }}</strong>
              </div>
              <div class="stat-cell">
                <span>Аптайм</span>
                <strong>{{ formatUptime(adminStats.uptimeSeconds) }}</strong>
              </div>
              <div class="stat-cell">
                <span>Комнаты (лобби / игра / финал)</span>
                <strong
                  >{{ adminStats.roomsLobby }} / {{ adminStats.roomsRunning }} /
                  {{ adminStats.roomsFinished }}</strong
                >
              </div>
              <div class="stat-cell">
                <span>Игроков / Стран</span>
                <strong>{{ adminStats.totalPlayers }} / {{ adminStats.activeCountries }}</strong>
              </div>
            </div>
          </div>

          <div class="admin-tabs">
            <button type="button" :class="{ active: adminTab === 'rooms' }" @click="adminTab = 'rooms'">
              Комнаты ({{ adminRooms.length }})
            </button>
            <button
              type="button"
              :class="{ active: adminTab === 'players' }"
              @click="
                adminTab = 'players';
                loadAdminPlayers();
              "
            >
              Игроки и баны ({{ adminPlayers }})
            </button>
          </div>

          <template v-if="adminTab === 'players'">
            <form class="admin-search" @submit.prevent="loadAdminPlayers">
              <input
                v-model="adminPlayerQuery"
                type="text"
                placeholder="Поиск по @username, имени или ID…"
              >
              <button type="submit" :disabled="adminPlayersLoading">Найти</button>
            </form>
            <p v-if="adminPlayersLoading" class="empty">Загрузка игроков…</p>
            <p v-else-if="!adminPlayersList.length" class="empty">Игроки не найдены.</p>
            <ul v-else class="admin-list">
              <li v-for="p in adminPlayersList" :key="p.actor">
                <div class="admin-row-info">
                  <strong>
                    {{ p.displayName }}
                    <span v-if="p.banned" class="status-badge banned">БАН</span>
                  </strong>
                  <div class="meta-row">
                    <span>ID #{{ p.actor }}</span>
                    <span v-if="p.telegramId">TG {{ p.telegramId }}</span>
                    <span v-if="p.hasAvatar">Аватар</span>
                    <span v-if="p.isPremium">Premium</span>
                    <span v-if="p.language">{{ p.language.toUpperCase() }}</span>
                  </div>
                  <div v-if="p.banned && p.banReason" class="meta-row ban-reason-text">
                    Причина: {{ p.banReason }}
                  </div>
                </div>
                <div class="admin-row-actions">
                  <button
                    v-if="p.actor !== me.actor"
                    type="button"
                    :class="p.banned ? 'open-btn' : 'admin-ban-btn'"
                    @click="toggleBan(p)"
                  >
                    <Ban v-if="!p.banned" :size="14" />
                    {{ p.banned ? "Разбанить" : "Забанить" }}
                  </button>
                </div>
              </li>
            </ul>
          </template>

          <template v-else>
            <p v-if="adminLoading" class="empty">Загрузка всех комнат…</p>
            <p v-else-if="!adminRooms.length" class="empty">Комнат на сервере пока нет.</p>
            <ul v-else class="admin-list">
              <li v-for="r in adminRooms" :key="r.code">
                <div class="admin-row-info">
                  <strong>{{ r.name }}</strong>
                  <div class="meta-row">
                    <span class="status-badge" :class="r.status">
                      {{
                        r.status === "lobby"
                          ? "Ожидание"
                          : r.status === "running"
                            ? `День ${r.tick}`
                            : "Завершена"
                      }}
                    </span>
                    <span>{{ r.visibility === "private" ? "Приватная" : "Публичная" }}</span>
                    <span>Хост: {{ r.hostName }}</span>
                    <span>{{ r.playersCount }}/{{ r.maxPlayers }}</span>
                    <span>{{ r.mapConfig.provinces }} пров.</span>
                  </div>
                </div>
                <div class="admin-row-actions">
                  <button
                    type="button"
                    class="admin-icon-link"
                    title="Скачать сохранение (.hegemony.json)"
                    aria-label="Скачать сохранение"
                    @click="adminExport(r.code)"
                  >
                    <Download :size="15" />
                  </button>
                  <a
                    v-if="r.status !== 'lobby'"
                    :href="`/admin?room=${encodeURIComponent(r.code)}`"
                    class="admin-audit-link"
                  >
                    Аудит
                  </a>
                  <button
                    type="button"
                    class="open-btn"
                    @click="
                      adminOpen = false;
                      emit('openRoom', { code: r.code, status: r.status });
                    "
                  >
                    Войти
                  </button>
                  <button
                    type="button"
                    class="admin-del-btn"
                    title="Удалить комнату"
                    @click="adminDelete(r.code, r.name)"
                  >
                    <Trash2 :size="16" />
                  </button>
                </div>
              </li>
            </ul>
          </template>
        </div>
      </div>
    </div>

    <GameDialog
      v-if="banTarget"
      :title="banTarget.banned ? 'Разбанить игрока' : 'Забанить игрока'"
      :busy="dialogBusy"
      @close="banTarget = undefined"
    >
      <form class="manage-form" @submit.prevent="confirmBan">
        <p v-if="banTarget.banned">
          Вернуть игроку <strong>{{ banTarget.displayName }}</strong> доступ к игре?
        </p>
        <template v-else>
          <p>
            Заблокировать <strong>{{ banTarget.displayName }}</strong> доступ ко всем комнатам и лобби.
          </p>
          <label class="field">
            <span>Причина (необязательно)</span>
            <input v-model="banReason" type="text" maxlength="200" placeholder="Спам, бот или нарушение">
          </label>
        </template>
        <button
          type="submit"
          :class="banTarget.banned ? 'open-btn' : 'destructive'"
          :disabled="dialogBusy"
        >
          {{ banTarget.banned ? "Разбанить" : "Забанить" }}
        </button>
      </form>
    </GameDialog>

    <GameDialog
      v-if="deleteTarget"
      title="Удалить комнату"
      :busy="dialogBusy"
      @close="deleteTarget = undefined"
    >
      <form class="manage-form" @submit.prevent="confirmAdminDelete">
        <p>
          Удалить комнату <strong>«{{ deleteTarget.name }}»</strong>? Все данные и карта будут стёрты без
          возможности восстановления.
        </p>
        <button type="submit" class="destructive" :disabled="dialogBusy">Удалить навсегда</button>
      </form>
    </GameDialog>
  </div>
</template>
<style scoped>
.hub-shell {
  min-height: 100dvh;
  background: linear-gradient(180deg, #ddecef 0%, #f1ece0 280px, #f4efe3 100%);
  color: var(--ink);
}
.hub-bar {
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
.hub-dock {
  display: inline-flex;
  align-items: center;
  background: #ece7da;
  border: 1px solid var(--line);
  border-radius: 999px;
  padding: 3px;
  gap: 2px;
}
.hub-dock button {
  width: 32px;
  height: 32px;
  min-height: 32px;
  padding: 0;
  border-radius: 50%;
  color: var(--ink);
  transition:
    background 0.14s,
    color 0.14s;
}
.hub-dock button:hover {
  background: #faf7f0;
}
.hub-dock button.gold {
  color: var(--amber);
}
.brand {
  display: inline-flex;
  align-items: center;
  gap: 9px;
  font: 600 22px / 1 var(--serif);
  color: var(--ink);
}
.brand :deep(.brand-mark) {
  background: var(--ink);
  border-radius: 9px;
  padding: 3px;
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
.hero-primary-group {
  display: flex;
  align-items: center;
  gap: 8px;
}
.hero-search-group {
  display: flex;
  align-items: center;
  gap: 8px;
  flex: 1;
  min-width: 260px;
}
.hidden-file {
  display: none;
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
  min-width: 220px;
  height: 44px;
  margin-top: 0;
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 4px 4px 4px 12px;
  border-radius: var(--r-md);
  background: var(--card);
  border: 1px solid var(--line);
  transition:
    border-color 0.14s,
    box-shadow 0.14s;
}
.code-form:focus-within {
  border-color: var(--ink);
  box-shadow: 0 0 0 2px rgba(227, 186, 97, 0.35);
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
  border: 0;
  border-radius: 0;
  background: transparent;
  color: var(--ink);
  font-size: 14px;
  outline: none;
  min-width: 0;
  box-shadow: none;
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
.admin-trigger {
  border-color: rgba(244, 201, 104, 0.5) !important;
  color: var(--gold) !important;
}
.admin-backdrop {
  position: fixed;
  inset: 0;
  z-index: 60;
  background: rgba(8, 30, 39, 0.72);
  backdrop-filter: blur(4px);
  display: grid;
  place-items: center;
  padding: 16px;
}
.ban-reason-text {
  color: var(--crimson);
}
.admin-ban-btn {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 36px;
  min-height: 36px;
  padding: 0 12px;
  border-radius: var(--r-sm);
  border: 1px solid #e2b4ae;
  background: #fdf2f0;
  color: var(--crimson);
  font-size: 12.5px;
  font-weight: 600;
}
.admin-modal {
  width: min(720px, 100%);
  max-height: 88dvh;
  background: var(--paper);
  color: var(--ink);
  border-radius: var(--r-lg);
  border: 1px solid rgba(227, 186, 97, 0.28);
  box-shadow: 0 24px 64px rgba(4, 16, 22, 0.5);
  display: grid;
  grid-template-rows: auto minmax(0, 1fr);
  overflow: hidden;
}
.admin-head {
  background: var(--pill);
  color: var(--ink);
  border-bottom: 1px solid var(--line);
  padding: 15px 18px;
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.admin-title {
  display: flex;
  align-items: center;
  gap: 12px;
}
.admin-title h2 {
  margin: 0;
  font: 600 18px / 1.2 var(--serif);
}
.admin-title p {
  margin: 4px 0 0;
  font-size: 13px;
  color: var(--muted);
}
.admin-head-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.admin-classic-link {
  display: inline-flex;
  align-items: center;
  height: 34px;
  padding: 0 13px;
  border-radius: 999px;
  background: var(--ink);
  color: var(--paper);
  text-decoration: none;
  font-size: 12.5px;
  font-weight: 600;
}
.admin-close {
  width: 34px;
  height: 34px;
  min-height: 34px;
  border-radius: 50%;
  background: #ece7da;
  border: 1px solid var(--line);
  color: var(--ink);
}
.admin-body {
  padding: 16px 20px;
  overflow-y: auto;
}
.admin-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.admin-list li {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 12px 16px;
  border-radius: 10px;
  background: #fffdf7;
  border: 1px solid var(--line);
}
.admin-row-info {
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.admin-row-info strong {
  font: 600 16px / 1.25 var(--serif);
}
.admin-row-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.admin-audit-link {
  display: inline-flex;
  align-items: center;
  height: 36px;
  padding: 0 12px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--paper);
  color: var(--ink);
  text-decoration: none;
  font-size: 13px;
  font-weight: 600;
}
.admin-row-actions .open-btn {
  margin-top: 0;
  min-height: 36px;
  height: 36px;
  padding: 0 12px;
}
.admin-del-btn {
  width: 36px;
  height: 36px;
  min-height: 36px;
  border-radius: 8px;
  border: 1px solid #e2b4ae;
  background: #fdf2f0;
  color: #9e3223;
}
.admin-icon-link {
  width: 36px;
  height: 36px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: var(--paper);
  color: var(--ink);
  display: inline-flex;
  align-items: center;
  justify-content: center;
  text-decoration: none;
}
.stats-accordion {
  margin-bottom: 16px;
  border: 1px solid var(--line);
  border-radius: 10px;
  background: #fffdf7;
  overflow: hidden;
}
.stats-toggle {
  width: 100%;
  min-height: 44px;
  padding: 10px 14px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  font-size: 13px;
  font-weight: 600;
  color: var(--ink);
  text-align: left;
}
.stats-toggle-title {
  display: inline-flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-variant-numeric: tabular-nums;
}
.stats-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
  gap: 8px;
  padding: 0 12px 12px;
  border-top: 1px solid var(--line);
  padding-top: 12px;
}
.stat-cell {
  padding: 8px 10px;
  border-radius: 8px;
  background: var(--paper);
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.stat-cell span {
  font-size: 12px;
  color: var(--muted);
}
.stat-cell strong {
  font-size: 14px;
  font-weight: 600;
  font-variant-numeric: tabular-nums;
}
@media (max-width: 640px) {
  .hub-bar {
    padding: 10px 12px;
    gap: 8px;
  }
  .brand {
    font-size: 19px;
  }
  .hub-right {
    gap: 6px;
  }
  .player-pill,
  .hub-bar .btn-label,
  .refresh-btn .btn-label {
    display: none;
  }
  .hub-bar .ghost-btn {
    width: 40px;
    height: 40px;
    min-height: 40px;
    padding: 0;
  }
  .hero-actions {
    flex-direction: column;
    align-items: stretch;
    gap: 10px;
  }
  .hero-primary-group {
    display: grid;
    grid-template-columns: 1fr auto;
    gap: 8px;
  }
  .create-btn {
    justify-content: center;
  }
  .hero-search-group {
    min-width: 0;
    width: 100%;
  }
  .code-form {
    min-width: 0;
    width: 100%;
  }
  .code-form input {
    font-size: 16px;
  }
  .refresh-btn {
    width: 44px;
    padding: 0;
    flex-shrink: 0;
  }
  .room-grid {
    grid-template-columns: 1fr;
  }
  .admin-backdrop {
    padding: 0;
  }
  .admin-modal {
    width: 100%;
    height: 100dvh;
    max-height: 100dvh;
    border-radius: 0;
  }
  .admin-head {
    padding: 12px 14px;
    flex-wrap: wrap;
    gap: 10px;
  }
  .admin-body {
    padding: 12px 14px max(20px, env(safe-area-inset-bottom));
  }
  .admin-list li {
    padding: 12px;
  }
  .admin-row-actions {
    width: 100%;
    justify-content: flex-end;
  }
}
.admin-tabs {
  display: flex;
  gap: 8px;
  margin-bottom: 12px;
}
.admin-tabs button {
  flex: 1;
  min-height: 36px;
  padding: 0 12px;
  border-radius: 8px;
  background: #163c4110;
  color: var(--ink);
  font-size: 13px;
  font-weight: 600;
}
.admin-tabs button.active {
  background: var(--ink);
  color: var(--paper);
}
.admin-search {
  display: flex;
  gap: 8px;
  margin-bottom: 12px;
}
.admin-search input {
  flex: 1;
  min-width: 0;
  height: 36px;
  padding: 0 12px;
  border-radius: 8px;
  border: 1px solid var(--line);
  background: #fffdf6;
  font-size: 14px;
}
.admin-search button {
  min-height: 36px;
  padding: 0 14px;
  border-radius: 8px;
  background: var(--ink);
  color: var(--paper);
  font-size: 13px;
  font-weight: 600;
}
.status-badge.banned {
  background: #f5d6d1;
  color: #8f2419;
  margin-left: 6px;
}
.profile-chip {
  cursor: pointer;
  display: inline-flex;
  align-items: center;
  gap: 8px;
  min-height: 38px;
  padding: 3px 13px 3px 4px;
  border-radius: 999px;
  background: var(--pill);
  border: 1px solid var(--line);
  box-shadow: 0 2px 8px rgba(24, 48, 59, 0.08);
  color: var(--ink);
  font-size: 13px;
  font-weight: 600;
}
.profile-chip:hover {
  border-color: var(--ink);
  background: #fffdf7;
}
.chip-avatar {
  width: 28px;
  height: 28px;
  border-radius: 50%;
  overflow: hidden;
  background: var(--ink);
  color: #f4cc6c;
  font: 700 12.5px var(--serif);
  display: grid;
  place-items: center;
}
.chip-avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}
@media (max-width: 720px) {
  .profile-chip {
    display: inline-flex !important;
    padding: 3px;
    min-height: 34px;
  }
  .chip-name {
    display: none;
  }
}
</style>
