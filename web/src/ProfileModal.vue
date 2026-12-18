<script setup lang="ts">
import {
  Bell,
  BellOff,
  Check,
  Crown,
  Eye,
  EyeOff,
  Link2,
  LogOut,
  Send,
  ShieldAlert,
  Sparkles,
  X,
} from "@lucide/vue";
import { computed, onMounted, onUnmounted, ref, watch } from "vue";
import {
  fetchPlayerProfile,
  type MeProfile,
  type PlayerProfile,
  profileUrl,
  updateNotifications,
  updatePrivacy,
} from "./api";

const props = defineProps<{
  actorId: number;
  me?: MeProfile;
}>();

const emit = defineEmits<{
  close: [];
  logout: [];
  toggleNotify: [enabled: boolean];
}>();

const profile = ref<PlayerProfile>();
const loading = ref(true);
const error = ref("");
const copied = ref(false);
const notifyBusy = ref(false);
const privacyBusy = ref(false);
const imgBroken = ref(false);

const tgHandle = computed(() => (profile.value?.username || "").replace(/^@/, "").trim());

const initial = computed(() => {
  const name = (profile.value?.displayName || "?").replace(/^@/, "");
  return (name[0] ?? "?").toUpperCase();
});

const joinedDate = computed(() => {
  if (!profile.value?.createdAt) return "";
  try {
    return new Intl.DateTimeFormat("ru-RU", {
      day: "numeric",
      month: "long",
      year: "numeric",
    }).format(new Date(profile.value.createdAt));
  } catch {
    return "";
  }
});

async function load() {
  loading.value = true;
  error.value = "";
  try {
    profile.value = await fetchPlayerProfile(props.actorId);
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось загрузить профиль.";
  } finally {
    loading.value = false;
  }
}

async function copyLink() {
  const url = profileUrl(props.actorId);
  try {
    await navigator.clipboard.writeText(url);
  } catch {}
  copied.value = true;
  setTimeout(() => {
    copied.value = false;
  }, 2000);
}

async function toggleNotify() {
  if (notifyBusy.value || !props.me) return;
  notifyBusy.value = true;
  try {
    const res = await updateNotifications(!(props.me.notifyDm ?? true));
    emit("toggleNotify", res.notifyDm);
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось обновить уведомления.";
  } finally {
    notifyBusy.value = false;
  }
}

async function togglePrivacy() {
  if (privacyBusy.value || !profile.value?.isMe) return;
  privacyBusy.value = true;
  error.value = "";
  try {
    const next = !(profile.value.showUsername ?? true);
    const res = await updatePrivacy(next);
    profile.value = { ...profile.value, showUsername: res.showUsername };
  } catch (e) {
    error.value = e instanceof Error ? e.message : "Не удалось обновить приватность.";
  } finally {
    privacyBusy.value = false;
  }
}

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape") emit("close");
}

watch(
  () => props.actorId,
  () => {
    imgBroken.value = false;
    load();
  },
  { immediate: true },
);
onMounted(() => window.addEventListener("keydown", onKey));
onUnmounted(() => window.removeEventListener("keydown", onKey));
</script>
<template>
  <div
    class="pm-backdrop"
    role="dialog"
    aria-modal="true"
    aria-label="Профиль игрока"
    @click.self="emit('close')"
    @keydown.esc="emit('close')"
  >
    <article class="pm-card">
      <div class="pm-head">
        <div class="pm-ident">
          <div class="pm-avatar" :class="{ premium: profile?.isPremium }">
            <img
              v-if="profile?.avatarUrl && !imgBroken"
              :src="profile.avatarUrl"
              alt=""
              class="pm-avatar-img"
              @error="imgBroken = true"
            >
            <span v-else>{{ initial }}</span>
            <Sparkles v-if="profile?.isPremium" :size="12" class="pm-star" />
          </div>
          <div class="pm-meta">
            <h2>{{ profile?.displayName ?? `Игрок #${actorId}` }}</h2>
            <p>
              <span>ID #{{ actorId }}</span>
              <span v-if="joinedDate">В игре с {{ joinedDate }}</span>
            </p>
          </div>
        </div>
        <button type="button" class="pm-close" aria-label="Закрыть" @click="emit('close')">
          <X :size="18" />
        </button>
      </div>

      <div class="pm-body">
        <p v-if="loading" class="pm-msg">Загружаем профиль…</p>
        <p v-else-if="error" class="pm-err" role="alert">{{ error }}</p>
        <template v-else-if="profile">
          <div v-if="profile.banned" class="pm-ban-note">
            <ShieldAlert :size="16" /> Аккаунт заблокирован администратором
          </div>

          <div class="pm-stats">
            <div class="pm-stat">
              <b>{{ profile.stats.roomsPlayed }}</b>
              <span>Игр сыграно</span>
            </div>
            <div class="pm-stat gold">
              <b><Crown :size="15" /> {{ profile.stats.wins }}</b>
              <span>Побед</span>
            </div>
            <div class="pm-stat">
              <b>{{ profile.stats.bestPoints }}</b>
              <span>Лучший счёт</span>
            </div>
            <div class="pm-stat">
              <b>{{ profile.stats.countriesFounded }}</b>
              <span>Стран основано</span>
            </div>
            <div class="pm-stat">
              <b>{{ profile.stats.totalCaptures }}</b>
              <span>Захватов</span>
            </div>
            <div class="pm-stat">
              <b>{{ profile.stats.totalTrades }}</b>
              <span>Сделок</span>
            </div>
          </div>

          <div class="pm-actions">
            <a
              v-if="tgHandle && (profile.showUsername !== false || profile.isMe)"
              :href="`https://t.me/${encodeURIComponent(tgHandle)}`"
              target="_blank"
              rel="noopener noreferrer"
              class="pm-btn tg"
            >
              <Send :size="16" />
              <span>Написать в Telegram (@{{ tgHandle }})</span>
              <em v-if="profile.isMe && profile.showUsername === false" class="pm-hidden-tag">скрыт</em>
            </a>

            <button
              v-if="profile.isMe && tgHandle"
              type="button"
              class="pm-btn"
              :disabled="privacyBusy"
              @click="togglePrivacy"
            >
              <Eye v-if="profile.showUsername !== false" :size="16" /><EyeOff v-else :size="16" />
              {{
                profile.showUsername !== false
                  ? "Telegram @username в профиле: виден"
                  : "Telegram @username в профиле: скрыт"
              }}
            </button>

            <button type="button" class="pm-btn share" @click="copyLink">
              <Check v-if="copied" :size="16" /><Link2 v-else :size="16" />
              {{ copied ? "Ссылка скопирована" : "Скопировать ссылку на профиль" }}
            </button>

            <button
              v-if="profile.isMe && (me?.hasTelegram || me?.botName)"
              type="button"
              class="pm-btn"
              :disabled="notifyBusy"
              @click="toggleNotify"
            >
              <Bell v-if="me?.notifyDm ?? true" :size="16" /><BellOff v-else :size="16" />
              {{
                (me?.notifyDm ?? true)
                  ? "Уведомления в Telegram: включены"
                  : "Уведомления в Telegram: выключены"
              }}
            </button>

            <button
              v-if="profile.isMe && me?.webSession"
              type="button"
              class="pm-btn danger"
              @click="emit('logout')"
            >
              <LogOut :size="16" /> Выйти из аккаунта
            </button>
          </div>
        </template>
      </div>
    </article>
  </div>
</template>
<style scoped>
.pm-backdrop {
  position: fixed;
  inset: 0;
  z-index: 75;
  background: #071b24c8;
  backdrop-filter: blur(5px);
  display: grid;
  place-items: center;
  padding: 16px;
}
.pm-card {
  width: min(440px, 100%);
  border-radius: 16px;
  overflow: hidden;
  background: var(--paper);
  border: 1px solid rgba(227, 186, 97, 0.28);
  box-shadow: 0 24px 64px rgba(4, 16, 22, 0.52);
}
.pm-head {
  background: linear-gradient(180deg, #103240 0%, var(--deep) 100%);
  color: var(--paper);
  padding: 16px 20px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  border-bottom: 1px solid rgba(227, 186, 97, 0.34);
}
.pm-ident {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
}
.pm-avatar {
  position: relative;
  width: 50px;
  height: 50px;
  border-radius: 50%;
  flex-shrink: 0;
  background: #1c5364;
  border: 2px solid #f4c96877;
  color: var(--paper);
  font: 700 21px var(--serif);
  display: grid;
  place-items: center;
}
.pm-avatar.premium {
  border-color: var(--gold);
  box-shadow: 0 0 0 3px #f4c96828;
}
.pm-avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  border-radius: 50%;
  display: block;
}
.pm-star {
  position: absolute;
  bottom: -2px;
  right: -2px;
  width: 18px;
  height: 18px;
  padding: 3px;
  border-radius: 50%;
  background: var(--gold);
  color: #103443;
}
.pm-meta {
  min-width: 0;
}
.pm-meta h2 {
  margin: 0;
  font: 600 19px / 1.2 var(--serif);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.pm-meta p {
  margin: 3px 0 0;
  font-size: 12.5px;
  color: #bdd8d4;
  display: flex;
  flex-wrap: wrap;
  gap: 2px 10px;
}
.pm-close {
  width: 34px;
  height: 34px;
  min-height: 34px;
  border-radius: 8px;
  background: #ffffff14;
  color: var(--paper);
  flex-shrink: 0;
}
.pm-close:hover {
  background: #ffffff28;
}
.pm-body {
  padding: 18px 20px 20px;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.pm-msg {
  text-align: center;
  color: var(--muted);
  margin: 16px 0;
}
.pm-err {
  color: #8f2419;
  background: #f5d6d1;
  padding: 10px 12px;
  border-radius: 8px;
  margin: 0;
  font-size: 13.5px;
}
.pm-ban-note {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 9px 12px;
  border-radius: 8px;
  background: #f5d6d1;
  color: #8f2419;
  font-size: 13px;
  font-weight: 600;
}
.pm-stats {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}
.pm-stat {
  background: #f2efe2;
  border: 1px solid #163c4116;
  border-radius: 10px;
  padding: 10px 8px;
  display: flex;
  flex-direction: column;
  align-items: center;
  text-align: center;
  gap: 2px;
}
.pm-stat.gold {
  background: #fcf3d6;
  border-color: #d6a43a55;
}
.pm-stat b {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font: 700 18px var(--serif);
  color: var(--ink);
}
.pm-stat.gold b svg {
  color: #b77b1a;
}
.pm-stat span {
  font-size: 11px;
  color: var(--muted);
  line-height: 1.2;
}
.pm-actions {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.pm-btn {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  width: 100%;
  min-height: 40px;
  padding: 0 14px;
  border-radius: 10px;
  background: #163c4112;
  color: var(--ink);
  font-size: 13.5px;
  font-weight: 600;
  text-decoration: none;
  border: 1px solid #163c411c;
  box-sizing: border-box;
}
.pm-btn svg {
  width: 16px;
  height: 16px;
  flex-shrink: 0;
}
.pm-btn:hover {
  background: #163c411e;
}
.pm-btn.tg {
  background: #229ed9;
  color: #ffffff;
  border-color: #1c88bc;
}
.pm-btn.tg:hover {
  background: #1c8ec5;
}
.pm-hidden-tag {
  font-style: normal;
  font-size: 11px;
  font-weight: 600;
  padding: 2px 7px;
  border-radius: 999px;
  background: rgba(8, 32, 42, 0.32);
  color: #f4f9fc;
  margin-left: 2px;
}
.pm-btn.share {
  background: var(--ink);
  color: var(--paper);
  border-color: var(--ink);
}
.pm-btn.share:hover {
  background: #164457;
}
.pm-btn.danger {
  background: #f8e4e0;
  color: #8f2419;
  border-color: #8f241933;
}
.pm-btn.danger:hover {
  background: #f3d2cb;
}
</style>
