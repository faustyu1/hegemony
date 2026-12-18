<script setup lang="ts">
import { BookOpen, Send, Users } from "@lucide/vue";
import { computed, onMounted, onUnmounted, ref } from "vue";
import {
  fetchRoomPreview,
  fetchShowcaseMaps,
  formatTickInterval,
  initialRoomCode,
  type RoomSummary,
  type ShowcaseMapItem,
  type WorldMap,
} from "./api";
import BrandMark from "./BrandMark.vue";
import MapPreviewCanvas from "./MapPreviewCanvas.vue";

defineProps<{ browser: boolean }>();
const emit = defineEmits<{ wiki: [] }>();
const params = new URLSearchParams(location.search);
const invite = params.get("join");
const roomCode = initialRoomCode();
const roomPreview = ref<RoomSummary>();
const showcase = ref<ShowcaseMapItem[]>([]);
const activeIdx = ref(0);
let cycleTimer = 0;

const activeMap = computed(() => showcase.value[activeIdx.value]);

const authQuery = new URLSearchParams();
if (roomCode) authQuery.set("room", roomCode);
if (invite) authQuery.set("join", invite);
const link = authQuery.toString()
  ? `/api/v1/auth/telegram?${authQuery.toString()}`
  : "/api/v1/auth/telegram";

const waterLabels: Record<string, string> = {
  landlocked: "Без моря",
  continent: "Материк",
  archipelago: "Архипелаг",
  islands: "Острова",
};

onMounted(async () => {
  fetchShowcaseMaps()
    .then((res) => {
      showcase.value = res.items;
      if (res.items.length > 1) {
        cycleTimer = window.setInterval(() => {
          activeIdx.value = (activeIdx.value + 1) % showcase.value.length;
        }, 6000);
      }
    })
    .catch(() => {});
  if (!roomCode) return;
  try {
    roomPreview.value = await fetchRoomPreview(roomCode);
  } catch {
    // Ignore missing room on login screen
  }
});

onUnmounted(() => {
  clearInterval(cycleTimer);
});
</script>
<template>
  <div class="landfall">
    <div v-if="activeMap" class="hero-map-bg" aria-hidden="true">
      <MapPreviewCanvas
        :map="activeMap.map as unknown as WorldMap"
        :water-mode="activeMap.config.waterMode"
        hide-overlay
      />
    </div>
    <div class="hero-grid" aria-hidden="true"></div>
    <div class="hero-scrim" aria-hidden="true"></div>

    <section class="hero-content">
      <div class="seal">
        <BrandMark :size="54" />
        <span class="seal-rule" aria-hidden="true" />
      </div>
      <h1>Гегемония</h1>
      <div v-if="roomPreview" class="invite-card">
        <div class="invite-label">Приглашение в комнату</div>
        <div class="invite-name">{{ roomPreview.name }}</div>
        <div class="invite-meta">
          <span><Users :size="14" /> {{ roomPreview.playersCount }}/{{ roomPreview.maxPlayers }}</span>
          <span>{{ roomPreview.mapConfig.provinces }} пров.</span>
          <span>{{ waterLabels[roomPreview.mapConfig.waterMode] ?? "Архипелаг" }}</span>
          <span>{{ formatTickInterval(roomPreview.tickIntervalMinutes, roomPreview.nightPause) }}</span>
        </div>
      </div>
      <p v-if="!browser">Откройте игру заново из Telegram.</p>
      <template v-else>
        <p v-if="params.has('login')" role="alert">Вход не завершён. Попробуйте ещё раз.</p>
        <p v-else>
          {{
            roomPreview
              ? "Войдите через Telegram, чтобы сразу вступить в эту комнату."
              : invite
                ? "Войдите, чтобы принять приглашение в страну."
                : "Онлайн-стратегия на процедурных картах. Экономика, дипломатия и войны в браузере и Telegram."
          }}
        </p>
      </template>
      <div class="landfall-actions">
        <a v-if="browser" :href="link"><Send :size="18" />Войти через Telegram</a>
        <button type="button" class="wiki-link" @click="emit('wiki')">
          <BookOpen :size="17" />Как играть
        </button>
      </div>
    </section>
  </div>
</template>
<style scoped>
.landfall {
  position: relative;
  min-height: 100dvh;
  display: grid;
  align-items: center;
  padding: clamp(24px, 7vw, 108px);
  background: var(--deep);
  color: var(--paper);
  overflow: hidden;
}
.hero-map-bg {
  position: absolute;
  inset: 0;
  z-index: 0;
  pointer-events: none;
  opacity: 0.72;
}
.hero-map-bg :deep(.preview-stage) {
  height: 100%;
  min-height: 100%;
  border-radius: 0;
  border: none;
}
.hero-grid {
  position: absolute;
  inset: 0;
  z-index: 1;
  pointer-events: none;
  background-image:
    linear-gradient(rgba(227, 186, 97, 0.05) 1px, transparent 1px),
    linear-gradient(90deg, rgba(227, 186, 97, 0.05) 1px, transparent 1px);
  background-size: 96px 96px;
}
.hero-scrim {
  position: absolute;
  inset: 0;
  z-index: 1;
  pointer-events: none;
  background:
    radial-gradient(
      circle at 18% 50%,
      rgba(11, 36, 47, 0.94) 0%,
      rgba(11, 36, 47, 0.72) 48%,
      rgba(11, 36, 47, 0.22) 100%
    ),
    linear-gradient(
      90deg,
      rgba(11, 36, 47, 0.96) 10%,
      rgba(11, 36, 47, 0.68) 48%,
      rgba(11, 36, 47, 0.16) 92%
    );
}
.hero-content {
  position: relative;
  z-index: 2;
  max-width: 470px;
}
.seal {
  display: flex;
  align-items: center;
  gap: 16px;
  color: var(--gold);
}
.seal-rule {
  height: 1px;
  width: 96px;
  background: linear-gradient(90deg, rgba(227, 186, 97, 0.7), transparent);
}
h1 {
  font: 600 clamp(40px, 6.2vw, 70px) / 1.08 var(--serif);
  letter-spacing: -0.03em;
  margin: 18px 0 14px;
  color: var(--paper);
}
.invite-card {
  margin: 18px 0 8px;
  padding: 14px 16px;
  border-radius: var(--r-md);
  background: rgba(11, 36, 47, 0.88);
  border: 1px solid rgba(227, 186, 97, 0.42);
}
.invite-label {
  font-size: 12.5px;
  color: var(--gold);
  font-weight: 500;
}
.invite-name {
  font: 600 20px / 1.3 var(--serif);
  margin: 4px 0 8px;
  color: var(--paper);
}
.invite-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 8px 16px;
  font-size: 13px;
  font-variant-numeric: tabular-nums;
  color: rgba(246, 242, 231, 0.86);
}
.invite-meta span {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
p:not([role]) {
  color: rgba(246, 242, 231, 0.9);
}
p {
  font-size: clamp(16px, 1.5vw, 18px);
  line-height: 1.55;
  text-wrap: pretty;
  margin: 10px 0 28px;
}
p[role="alert"] {
  background: rgba(158, 50, 41, 0.24);
  border: 1px solid rgba(235, 130, 118, 0.45);
  color: #fdebe8;
  padding: 10px 14px;
  border-radius: var(--r-sm);
}
.landfall-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}
a {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  padding: 13px 22px;
  min-height: 48px;
  color: var(--deep);
  font-weight: 600;
  font-size: 15.5px;
  background: var(--gold);
  border-radius: var(--r-md);
  text-decoration: none;
  transition: background 0.15s;
}
a:hover {
  background: #ecc875;
}
.wiki-link {
  padding: 13px 20px;
  min-height: 48px;
  border-radius: var(--r-md);
  border: 1px solid rgba(246, 242, 231, 0.3);
  background: rgba(11, 36, 47, 0.72);
  color: var(--paper);
  font-weight: 600;
  font-size: 15px;
  transition:
    background 0.15s,
    border-color 0.15s;
}
.wiki-link:hover {
  background: rgba(20, 62, 79, 0.9);
  border-color: rgba(227, 186, 97, 0.65);
}
@media (max-width: 680px) {
  .landfall {
    align-items: end;
    padding: 20px 18px max(28px, env(safe-area-inset-bottom));
  }
  .hero-scrim {
    background: linear-gradient(
      0deg,
      rgba(11, 36, 47, 0.97) 22%,
      rgba(11, 36, 47, 0.84) 56%,
      rgba(11, 36, 47, 0.25) 95%
    );
  }
  a,
  .wiki-link {
    width: 100%;
    justify-content: center;
  }
}
</style>
