<script setup lang="ts">
import { BookOpen, Crown, Send, Users } from "@lucide/vue";
import { computed, onMounted, ref } from "vue";
import {
  fetchRoomPreview,
  fetchShowcaseMaps,
  formatTickInterval,
  initialRoomCode,
  type RoomSummary,
  type ShowcaseMapItem,
  type WorldMap,
} from "./api";
import MapPreviewCanvas from "./MapPreviewCanvas.vue";

defineProps<{ browser: boolean }>();
const emit = defineEmits<{ wiki: [] }>();
const params = new URLSearchParams(location.search);
const invite = params.get("join");
const roomCode = initialRoomCode();
const roomPreview = ref<RoomSummary>();
const showcase = ref<ShowcaseMapItem[]>([]);
const activeIdx = ref(0);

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
    })
    .catch(() => {});
  if (!roomCode) return;
  try {
    roomPreview.value = await fetchRoomPreview(roomCode);
  } catch {
    // Ignore missing room on login screen
  }
});
</script>
<template>
  <div class="landfall">
    <div v-if="activeMap" class="hero-map-bg" aria-hidden="true">
      <MapPreviewCanvas
        :map="activeMap.map as unknown as WorldMap"
        :water-mode="activeMap.config.waterMode"
      />
    </div>
    <div class="hero-scrim" aria-hidden="true"></div>

    <section class="hero-content">
      <div class="seal"><Crown :size="36" :stroke-width="1.5" /></div>
      <h1>Гегемония</h1>
      <div v-if="roomPreview" class="invite-card">
        <div class="invite-eyebrow">Приглашение в комнату</div>
        <div class="invite-name">{{ roomPreview.name }}</div>
        <div class="invite-meta">
          <span><Users :size="14" /> {{ roomPreview.playersCount }}/{{ roomPreview.maxPlayers }}</span>
          <span>{{ roomPreview.mapConfig.provinces }} провинций</span>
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
                : "Создавайте комнаты, настраивайте карту мира и ведите свою державу к победе."
          }}
        </p>
      </template>
      <div class="landfall-actions">
        <a v-if="browser" :href="link"><Send :size="19" />Войти через Telegram</a>
        <button type="button" class="wiki-link" @click="emit('wiki')">
          <BookOpen :size="18" />Вики · как играть
        </button>
      </div>

      <div v-if="showcase.length > 1" class="map-switcher">
        <button
          v-for="(item, idx) in showcase"
          :key="item.id"
          type="button"
          class="map-pill"
          :aria-pressed="activeIdx === idx"
          @click="activeIdx = idx"
        >
          {{ item.label }}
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
  padding: clamp(20px, 8vw, 120px);
  background: #113946;
  color: var(--paper);
  overflow: hidden;
}
.hero-map-bg {
  position: absolute;
  inset: 0;
  z-index: 0;
  pointer-events: none;
}
.hero-map-bg :deep(.preview-wrap) {
  height: 100%;
  border-radius: 0;
  border: none;
}
.hero-map-bg :deep(.preview-tools) {
  display: none;
}
.hero-scrim {
  position: absolute;
  inset: 0;
  z-index: 1;
  pointer-events: none;
  background: linear-gradient(90deg, #0b2c38f2 8%, #0d303cc4 46%, #0d303c38 88%);
}
.hero-content {
  position: relative;
  z-index: 2;
  max-width: 480px;
  text-shadow: 0 2px 6px #092f38;
}
.seal {
  display: flex;
  align-items: center;
  gap: 14px;
  color: var(--gold);
}
.seal:after {
  content: "";
  height: 1px;
  width: 124px;
  background: linear-gradient(90deg, #f4c968, transparent);
}
h1 {
  font: 600 clamp(38px, 6.6vw, 72px) / 1.2 var(--serif);
  letter-spacing: -0.045em;
  margin: 16px 0;
}
.invite-card {
  margin: 18px 0 8px;
  padding: 14px 16px;
  border-radius: 10px;
  background: rgba(13, 48, 60, 0.84);
  border: 1px solid rgba(244, 201, 104, 0.48);
  text-shadow: none;
}
.invite-eyebrow {
  font-size: 12px;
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
  color: rgba(250, 248, 239, 0.85);
}
.invite-meta span {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}
p:not([role]) {
  color: var(--paper);
}
p {
  font-size: clamp(16px, 1.7vw, 20px);
  line-height: 1.55;
  text-wrap: balance;
  margin: 20px 0 28px;
}
p[role="alert"] {
  text-shadow: none;
}
.landfall-actions {
  display: flex;
  flex-wrap: wrap;
  gap: 12px;
}
a {
  display: inline-flex;
  align-items: center;
  gap: 12px;
  padding: 16px 24px;
  color: var(--ink);
  font-weight: 600;
  font-size: 17px;
  background: var(--gold);
  border-radius: 8px;
  text-decoration: none;
  text-shadow: none;
  transition: background 0.16s;
}
a:hover {
  background: #ffdf8a;
}
.wiki-link {
  padding: 15px 20px;
  border-radius: 8px;
  border: 1px solid #faf8ef55;
  background: #0d303cc8;
  color: var(--paper);
  font-weight: 600;
  font-size: 16px;
  text-shadow: none;
  transition:
    background 0.16s,
    border-color 0.16s;
}
.wiki-link:hover {
  background: #174959e0;
  border-color: var(--gold);
}
.map-switcher {
  margin-top: 28px;
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.map-pill {
  min-height: 32px;
  padding: 4px 12px;
  border-radius: 6px;
  border: 1px solid rgba(250, 248, 239, 0.28);
  background: rgba(11, 44, 56, 0.72);
  color: rgba(250, 248, 239, 0.86);
  font-size: 13px;
  font-weight: 500;
  text-shadow: none;
  transition:
    background 0.15s,
    border-color 0.15s,
    color 0.15s;
}
.map-pill:hover {
  border-color: var(--gold);
}
.map-pill[aria-pressed="true"] {
  background: rgba(244, 201, 104, 0.2);
  border-color: var(--gold);
  color: var(--gold);
}
@media (max-width: 680px) {
  .landfall {
    align-items: end;
    padding: 20px 16px max(24px, env(safe-area-inset-bottom));
  }
  .hero-scrim {
    background: linear-gradient(0deg, #092631f5 18%, #0b2f3cd6 56%, #0b2f3c40 92%);
  }
  a,
  .wiki-link {
    width: 100%;
    justify-content: center;
  }
  .map-switcher {
    margin-top: 20px;
  }
}
</style>
