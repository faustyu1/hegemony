<script setup lang="ts">
import {
  Anchor,
  ArrowLeft,
  BookOpen,
  Castle,
  Check,
  Coins,
  Factory,
  Globe,
  House,
  Landmark,
  Link2,
  MapPin,
  RefreshCw,
  Scale,
  Shield,
  Smile,
  Tent,
  Users,
  Wheat,
} from "@lucide/vue";
import { computed, onMounted, onUnmounted, ref, shallowRef, watch } from "vue";
import {
  AuthRequired,
  amount,
  BannedError,
  command,
  fetchMe,
  initialRoomCode,
  type MeProfile,
  type Model,
  readWorld,
  roomInviteUrl,
  type State,
  setActiveRoom,
} from "./api";
import BrandMark from "./BrandMark.vue";
import CampaignView from "./CampaignView.vue";
import { readCamera } from "./camera";
import { events } from "./campaign";
import DayClock from "./DayClock.vue";
import FlagMark from "./FlagMark.vue";
import HostControlModal from "./HostControlModal.vue";
import LobbyHub from "./LobbyHub.vue";
import MapView from "./MapView.vue";
import MarketView from "./MarketView.vue";
import ProfileModal from "./ProfileModal.vue";
import RoomCreator from "./RoomCreator.vue";
import RoomLobby from "./RoomLobby.vue";
import TelegramLogin from "./TelegramLogin.vue";
import ColorStudio from "./ui/ColorStudio.vue";
import GameSelect from "./ui/GameSelect.vue";
import GameSlider from "./ui/GameSlider.vue";
import ProvinceSheet from "./ui/ProvinceSheet.vue";
import WikiModal from "./WikiModal.vue";

const me = ref<MeProfile>();
const view = ref<"boot" | "hub" | "create" | "lobby" | "game">("boot");
const currentRoomCode = ref("");
const inviteRoomCode = ref(initialRoomCode());
const copiedRoomLink = ref(false);
const state = shallowRef<State>();
const auth = ref("");
const bannedMsg = ref("");
const wiki = ref(false);
const hostPanel = ref(false);
const profileActorId = ref(0);
const avatarBroken = ref(false);
function openProfile(actorId: number) {
  if (actorId > 0) profileActorId.value = actorId;
}
async function logout() {
  try {
    const response = await fetch("/api/v1/auth/logout", { method: "POST" });
    if (response.ok) {
      location.replace("/");
      return;
    }
  } catch {}
  error.value = "Не удалось выйти. Попробуйте ещё раз.";
}
const epoch = ref(Date.now() - performance.now());
const locked = computed(() =>
  state.value?.clock ? state.value.clock.phase !== "day" : !!state.value?.paused,
);
const section = ref("");
function chatSeenKey(): string {
  const cid = state.value?.country?.id ?? 0;
  return cid ? `hegemony_chat_seen_${currentRoomCode.value || "global"}_${cid}` : "";
}
const lastSeenChatId = ref(0);
function syncSeenChat() {
  const k = chatSeenKey();
  if (!k) {
    lastSeenChatId.value = 0;
    return;
  }
  const raw = Number(localStorage.getItem(k) || "0");
  lastSeenChatId.value = Number.isFinite(raw) ? raw : 0;
}
function markChatSeen() {
  const k = chatSeenKey();
  const latest = state.value?.latestChatId ?? 0;
  if (k && latest > lastSeenChatId.value) {
    lastSeenChatId.value = latest;
    try {
      localStorage.setItem(k, String(latest));
    } catch {}
  }
}
const unreadChat = computed(() => {
  const st = state.value;
  if (!st?.country || !st.latestChatId) return false;
  if (tab.value === "Мир" && section.value === "Чат") return false;
  if (me.value && st.latestChatActor === me.value.actor) return false;
  return st.latestChatId > lastSeenChatId.value;
});
watch(
  () => [currentRoomCode.value, state.value?.country?.id],
  () => syncSeenChat(),
);
watch(
  () => [tab.value, section.value, state.value?.latestChatId],
  () => {
    if (tab.value === "Мир" && section.value === "Чат") markChatSeen();
  },
);
function showSection(view: string) {
  section.value = view;
  tab.value = "Мир";
}
function locate(id: number) {
  if (id > 0) selected.value = id;
  tab.value = "Город";
}

const selected = ref(1),
  full = ref(false),
  error = ref(""),
  busy = ref(false),
  tab = ref("Город");
const country = computed(() => state.value?.country);
const declineDays = computed(() =>
  Math.max(country.value?.hungerDays ?? 0, country.value?.idleDays ?? 0),
);
const report = computed(() => country.value?.report);
const current = computed(() => state.value?.provinces.find((p) => p.id === selected.value));
const slots = computed(() =>
  Math.max(current.value?.buildings?.length ?? 0, state.value?.tech?.economy === 4 ? 5 : 4),
);
const terrain = { plains: "Равнина", coast: "Побережье", hills: "Холмы" };
const modifier = {
  none: "",
  ore_ridge: "Рудный хребет. Заводы +40%, рост населения −15%.",
  chernozem: "Чернозём. Фермы дают ещё на 40% больше.",
  trade_hub: "Торговый узел. Банки +30%, ещё один маршрут.",
  grand_hub: "Великий узел. Банки +25% и 300 очков сезона вместо 150.",
};
const catalog = {
  bank: [Landmark, "Банк", "+25 золота в день"],
  farm: [Wheat, "Ферма", "+35 еды до бонусов"],
  factory: [Factory, "Завод", "+20 пром. за 5 золота"],
  house: [House, "Жилой квартал", "+4% счастья, +15 мест"],
  barracks: [Tent, "Казарма", "Содержание 5 золота"],
  port: [Anchor, "Порт", "Открывает морские пути"],
  air_defense: [Shield, "ПВО", "Содержание 5 пром."],
} as const;
const blocked = {
  limit: "Лимит",
  full: "Нет мест",
  technology: "Доктрина III",
  terrain: "Нужен берег",
  funds: "Не хватает золота",
};
const name = ref(""),
  color = ref("#B84839"),
  flag = ref<Model["Flag"]>("diagonal");
const flags = { diagonal: "Диагональ", stripe: "Полоса", cross: "Крест", diamond: "Ромб" };
const palette = ["#B84839", "#3566B1", "#2D8168", "#9555A5", "#D08B24", "#444766"];
const used = computed(() => new Set(state.value?.provinces.map((p) => p.ownerColor?.toUpperCase())));
const tax = ref(15),
  open = ref(true);
const loading = ref(false);
let version = 0;
let etag = "";
async function load(passive = false) {
  const v = ++version;
  if (!passive) loading.value = true;
  try {
    const response = await readWorld(passive, etag);
    if (v !== version) return;
    epoch.value = response.epoch;
    if (!response.state) return;
    etag = response.tag;
    const next = response.state;
    const first = !state.value;
    const entered = next.country && state.value?.country?.id !== next.country.id;
    if (state.value?.country && !next.country) {
      tab.value = "Город";
      name.value = "";
      error.value = "Вы больше не состоите в стране.";
    }
    if (first)
      selected.value =
        readCamera(next)?.selected ??
        (next.country?.capitalId || undefined) ??
        next.provinces.find((p) => p.canFound)?.id ??
        1;
    state.value = next;
    if (!passive || entered) {
      error.value = "";
      if (next.country) {
        tax.value = next.country.taxRate / 100;
        open.value = next.country.bordersOpen;
      }
    }
    if (next.country && tab.value === "Вступить") showSection("Совет");
    if (first && next.final) showSection("Рейтинг");
    else if (first && !next.country && new URLSearchParams(location.search).has("join"))
      showSection("Вступить");
    if (first && used.value.has(color.value))
      color.value = palette.find((c) => !used.value.has(c)) ?? "#913A55";
  } catch (e) {
    if (v !== version) return;
    if (e instanceof BannedError) {
      bannedMsg.value = e.message;
      state.value = undefined;
      disconnectStream();
      return;
    }
    if (e instanceof AuthRequired) {
      auth.value = e.message;
      state.value = undefined;
      if (stream) {
        stream.onclose = null;
        stream.close();
      }
      clearTimeout(retry);
      return;
    }
    if (!passive) error.value = "Нет связи с игровым миром. Обновите карту.";
  } finally {
    loading.value = false;
  }
}
async function run(send: () => Promise<unknown>, next?: string) {
  if (busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await send();
    await load();
    if (next) tab.value = next;
  } catch (e) {
    await load(true);
    error.value = (e as Error).message;
  } finally {
    busy.value = false;
  }
}
function found() {
  run(() =>
    command("/countries", {
      name: name.value.trim(),
      flag: flag.value,
      color: color.value,
      provinceId: selected.value,
      ruinId: current.value?.ruin?.formerId,
    }),
  );
}
function build(kind: Model["Building"]) {
  run(() => command(`/provinces/${selected.value}/build`, { building: kind }));
}
function policy() {
  run(() =>
    command("/country/policy", { taxRate: Math.round(tax.value * 100), bordersOpen: open.value }),
  );
}
function citizenAction(kind: "work" | "festival" | "mobilize") {
  run(() => command("/country/citizen-action", { kind }));
}
function toggleReady() {
  run(() => command("/country/ready", {}));
}
watch(selected, () => {
  error.value = "";
  if (tab.value === "Казна" || tab.value === "Биржа") tab.value = "Город";
});
function exitMap(e: KeyboardEvent) {
  if (e.key === "Escape") full.value = false;
}
function disconnectStream() {
  clearTimeout(retry);
  if (stream) {
    stream.onclose = null;
    stream.close();
    stream = undefined;
  }
}

function syncRoomUrl(code: string) {
  const url = new URL(location.href);
  if (code) url.searchParams.set("room", code);
  else url.searchParams.delete("room");
  history.replaceState(null, "", url.pathname + url.search);
}

function goHub() {
  disconnectStream();
  setActiveRoom("");
  currentRoomCode.value = "";
  state.value = undefined;
  etag = "";
  error.value = "";
  syncRoomUrl("");
  view.value = "hub";
}

async function openRoom(room: { code: string; status: string }) {
  disconnectStream();
  currentRoomCode.value = room.code;
  syncRoomUrl(room.code);
  if (room.status === "lobby") {
    setActiveRoom("");
    state.value = undefined;
    view.value = "lobby";
    return;
  }
  setActiveRoom(room.code);
  etag = "";
  state.value = undefined;
  view.value = "game";
  await load();
  if (!auth.value && view.value === "game") {
    connect();
  }
}

async function copyCurrentRoomLink() {
  if (!currentRoomCode.value) return;
  try {
    await navigator.clipboard.writeText(roomInviteUrl(currentRoomCode.value));
    copiedRoomLink.value = true;
    window.setTimeout(() => {
      copiedRoomLink.value = false;
    }, 2000);
  } catch {}
}

function refreshClock() {
  if (view.value === "game" && !auth.value && !document.hidden && !busy.value && !loading.value)
    load(true);
}
let timer: number, retry: number;
let stream: WebSocket | undefined;
function connect() {
  if (!currentRoomCode.value || view.value !== "game") return;
  const url = new URL(`/api/v1/rooms/${encodeURIComponent(currentRoomCode.value)}/live`, location.href);
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  stream = new WebSocket(url);
  stream.onmessage = () => {
    if (state.value && view.value === "game") refreshClock();
  };
  stream.onclose = () => {
    if (view.value === "game") {
      retry = window.setTimeout(connect, 5000);
    }
  };
}
onMounted(async () => {
  try {
    me.value = await fetchMe();
    view.value = "hub";
    const qp = Number(new URLSearchParams(location.search).get("profile") || "0");
    if (Number.isInteger(qp) && qp > 0) profileActorId.value = qp;
  } catch (e) {
    if (e instanceof BannedError) {
      bannedMsg.value = e.message;
      state.value = undefined;
      disconnectStream();
      return;
    }
    if (e instanceof AuthRequired) {
      auth.value = e.message;
    } else {
      error.value = "Нет связи с сервером.";
    }
  }
  window.addEventListener("keydown", exitMap);
  document.addEventListener("visibilitychange", refreshClock);
  let polls = 0;
  timer = window.setInterval(() => {
    if (view.value !== "game") return;
    if (stream?.readyState !== WebSocket.OPEN || ++polls >= 8) {
      polls = 0;
      refreshClock();
    }
  }, 3500);
});
onUnmounted(() => {
  clearInterval(timer);
  disconnectStream();
  document.removeEventListener("visibilitychange", refreshClock);
  window.removeEventListener("keydown", exitMap);
});
const ledger = computed(() => {
  const r = report.value;
  return r
    ? {
        Налоги: r.tax,
        Банки: r.banks,
        Участники: r.coop,
        Маршруты: r.trade ?? 0,
        Содержание: -r.maintenance,
        "Золото за день": r.goldDelta,
        Провизия: r.foodDelta,
        Промышленность: r.industryDelta,
      }
    : null;
});
const panel = ref<HTMLElement>();
watch(
  [tab, selected, () => country.value?.id, () => report.value?.tick, error],
  () => {
    panel.value?.scrollTo({ top: 0 });
  },
  { flush: "post" },
);
const provinces = computed(
  () =>
    state.value?.provinces.map((p) => ({
      id: p.id,
      name: p.name,
      detail: `№ ${p.id} · ${terrain[p.terrain]} · ${p.ruin ? `Руины · ${p.ruin.name}` : (p.ownerName ?? "Свободна")}`,
      color: p.ownerColor,
    })) ?? [],
);
const tabs = computed(() =>
  country.value ? ["Город", "Казна", "Биржа", "Мир"] : ["Город", "Вступить", "Мир"],
);
const tabIcons: Record<string, typeof Castle> = {
  Город: Castle,
  Казна: Landmark,
  Биржа: Scale,
  Мир: Globe,
  Вступить: Users,
};
const isCompactCity = computed(() => tab.value === "Город" && !!country.value && !current.value?.ruin);
const offers = computed(() => current.value?.offers?.filter((o) => o.blocked !== "terrain"));
</script>
<template>
  <div v-if="bannedMsg" class="banned-screen" role="alert">
    <Shield :size="40" />
    <h1>Доступ заблокирован</h1>
    <p>{{ bannedMsg }}</p>
  </div>
  <TelegramLogin v-else-if="auth" :browser="auth === 'login'" @wiki="wiki = true" />
  <RoomCreator
    v-else-if="view === 'create'"
    @back="view = 'hub'"
    @created="(code) => openRoom({ code, status: 'lobby' })"
  />
  <RoomLobby
    v-else-if="view === 'lobby' && currentRoomCode"
    :code="currentRoomCode"
    @back="goHub"
    @started="(code) => openRoom({ code, status: 'running' })"
    @open-profile="openProfile"
  />
  <LobbyHub
    v-else-if="view === 'hub' && me"
    :me="me"
    :invite-room-code="inviteRoomCode"
    @open-room="openRoom"
    @create="view = 'create'"
    @wiki="wiki = true"
    @open-profile="openProfile"
    @toggle-notify="
      (v: boolean) => {
        if (me) me = { ...me, notifyDm: v };
      }
    "
    @clear-invite="
      inviteRoomCode = '';
      syncRoomUrl('');
    "
  />
  <main v-else-if="view === 'game' && state && current" :class="{ full, 'compact-mode': isCompactCity }">
    <header v-show="!full" class="hud-bar">
      <div class="hud-left">
        <button type="button" class="hud-pill-icon" title="В лобби" aria-label="В лобби" @click="goHub">
          <ArrowLeft :size="16" />
        </button>
        <strong v-if="!country" class="hud-pill-brand"
          ><BrandMark :size="20" /><span>Гегемония</span></strong
        >
        <button
          v-else
          type="button"
          class="hud-pill-brand"
          :title="`К столице · ${country.name}`"
          @click="
            selected = country.capitalId || selected;
            tab = 'Город';
          "
        >
          <FlagMark :color="country.color" :pattern="country.flag" />
          <span>{{ country.name }}</span>
        </button>
      </div>

      <div class="hud-center">
        <template v-if="country">
          <span class="res-pill gold" title="Золото">
            <Coins :size="16" /><b>{{ amount(country.gold) }}</b>
          </span>
          <span class="res-pill food" :class="{ danger: state.forecast?.starving }" title="Провизия">
            <Wheat :size="16" /><b>{{ amount(country.food) }}</b>
          </span>
          <span
            class="res-pill ind"
            :class="{ danger: state.forecast?.shortage }"
            title="Промышленность"
          >
            <Factory :size="16" /><b>{{ amount(country.industry) }}</b>
          </span>
        </template>
        <div v-else class="hud-spectator">
          Наблюдатель<template v-if="state.roomName"> · {{ state.roomName }}</template>
        </div>
        <div class="hud-clock">
          <DayClock
            v-if="state.clock && !state.final"
            :clock="state.clock"
            :tick="state.tick"
            :epoch="epoch"
            @boundary="refreshClock"
          />
          <span v-else class="hud-final-pill">Финал · Д. {{ state.tick }}</span>
        </div>
      </div>

      <div class="hud-right">
        <button
          v-if="state.isHost || state.isAdmin"
          type="button"
          class="hud-pill-icon gold"
          title="Пульт хоста"
          aria-label="Пульт хоста"
          @click="hostPanel = true"
        >
          <Shield :size="16" />
        </button>
        <button
          type="button"
          class="hud-pill-icon"
          :class="{ ok: copiedRoomLink }"
          :title="copiedRoomLink ? 'Ссылка скопирована' : 'Скопировать ссылку на комнату'"
          aria-label="Скопировать ссылку на комнату"
          @click="copyCurrentRoomLink"
        >
          <Check v-if="copiedRoomLink" :size="16" /><Link2 v-else :size="16" />
        </button>
        <button
          type="button"
          class="hud-pill-icon"
          title="Вики по игре"
          aria-label="Вики по игре"
          @click="wiki = true"
        >
          <BookOpen :size="16" />
        </button>
        <button
          type="button"
          class="hud-pill-icon"
          :class="{ spin: loading }"
          title="Обновить карту"
          aria-label="Обновить карту"
          @click="load()"
        >
          <RefreshCw :size="15" />
        </button>

        <button
          v-if="me"
          type="button"
          class="hud-avatar"
          :title="`Профиль · ${me.displayName}`"
          aria-label="Мой профиль"
          @click="openProfile(me.actor)"
        >
          <img
            v-if="me.avatarUrl && !avatarBroken"
            :src="me.avatarUrl"
            alt=""
            @error="avatarBroken = true"
          >
          <template v-else>{{ (me.displayName.replace(/^@/, "")[0] ?? "?").toUpperCase() }}</template>
        </button>
      </div>
    </header>
    <MapView
      :state="state"
      :current="current"
      :full="full"
      :compact="isCompactCity"
      @select="locate"
      @expand="full = !full"
    />
    <ProvinceSheet v-show="!full" :class="{ 'compact-sheet': isCompactCity }" :caption="current.name">
      <nav class="play-tabs mobile-only-tabs">
        <button
          type="button"
          v-for="t in tabs"
          :key="t"
          :aria-pressed="tab === t"
          @click="
            section = '';
            tab = t;
          "
        >
          {{ t }}<i v-if="t === 'Мир' && unreadChat" class="unread-dot" aria-hidden="true" />
        </button>
      </nav>
      <div ref="panel" class="panel">
        <div :key="tab" class="tab-body">
          <button type="button" class="pause-note" v-if="state.final" @click="showSection('Рейтинг')">
            Сезон завершён · Итоговый рейтинг
          </button>
          <button
            v-else-if="
              !locked &&
              country &&
              state.ready &&
              state.ready.total > 0 &&
              !state.tech?.underground &&
              state.role !== 'citizen'
            "
            type="button"
            class="ready-banner"
            :class="{ active: state.ready.ready }"
            :disabled="busy"
            @click="toggleReady"
          >
            <Check :size="15" />
            <span>{{ state.ready.ready ? "Вы готовы к расчёту" : "Я готов к расчёту дня" }}</span>
            <b>{{ state.ready.count }}/{{ state.ready.total }}</b>
          </button>
          <p v-else-if="locked" class="pause-note">
            {{
              state.clock?.phase === "night"
                ? "Ночь. Строить и торговать можно с 09:00 МСК."
                : state.clock?.phase === "processing"
                  ? "Идёт расчёт дня. Карта обновится автоматически."
                  : "Игра на паузе. Карта и отчёты доступны."
            }}
          </p>
          <p v-if="error" role="alert">{{ error }}</p>
          <div
            v-if="country && declineDays && !state.final && (tab === 'Город' || tab === 'Казна')"
            class="decline"
            role="status"
          >
            <b
              >{{ (country.idleDays ?? 0) > (country.hungerDays ?? 0) ? "Запустение" : "Голод" }} · день
              {{ declineDays }}</b
            >
            <div v-if="report?.lostPeople">Потеряно жителей за день — {{ report.lostPeople }}.</div>
            <div v-if="report?.buildingLost">Разрушена постройка.</div>
            <div v-if="declineDays >= 7">С 10-го дня без жителей столица станет руинами.</div>
            <div v-else-if="declineDays >= 4">Ежедневные потери вырастут с 10% до 20% на 7-й день.</div>
            <div v-else>С 4-го дня начнутся потери населения.</div>
            <div v-if="country.hungerDays">Пополните запасы еды до следующего расчёта.</div>
            <div v-if="country.idleDays">Активность проверим при следующем расчёте.</div>
          </div>
          <template v-if="tab === 'Город'">
            <h1 v-if="!country && !state.final && !state.founded">Выберите столицу</h1>
            <button v-if="state.event" type="button" class="event-label" @click="showSection('События')">
              {{ events[state.event] }} · до дня {{ state.eventUntil }}
            </button>
            <p v-if="state.tech?.underground">Подполье · {{ state.tech.resistance }} из 8</p>
            <p v-if="current.colony">Колонизация до дня {{ state.tick + 1 }}</p>
            <p v-if="current.radiation">Земля заражена до дня {{ current.radiation }}</p>
            <GameSelect label="Провинция" :options="provinces" v-model="selected" searchable
              ><MapPin /></GameSelect
            >
            <div class="remains" v-if="current.ruin">
              <h2>
                <FlagMark :color="current.ruin.color" :pattern="current.ruin.flag" />Руины ·
                {{ current.ruin.name }}
              </h2>
              <p>
                {{
                  current.ruin.cause === "hunger" ? "Жителей погубил голод." : "Жители покинули город."
                }} Руины исчезнут в день {{ current.ruin.expires }}.
              </p>
              <p v-if="!state.final && (!state.founded || country)">
                Восстановление стоит 200 золота.
                {{ country ? "Нужен проход из соседней провинции." : "Из стартовых 600 останется 400." }}
              </p>
            </div>
            <div class="description">
              <b>{{ terrain[current.terrain] }}</b>
              {{
                {
                  plains: "Фермы дают на 15% больше еды.",
                  coast: "Здесь можно построить порт.",
                  hills: "Защита +25%, стройка дороже на 20%.",
                }[current.terrain]
              }}
              {{ modifier[current.modifier] }}
            </div>
            <form
              v-if="!country && (current.canFound || (current.ruin && !state.founded && !state.final))"
              @submit.prevent="found"
            >
              <label
                >Название страны<input
                  v-model="name"
                  required
                  minlength="2"
                  maxlength="64"
                  :placeholder="current.name"
                  autocomplete="off"
                ></label
              >
              <fieldset>
                <legend>Цвет на карте</legend>
                <div class="colors">
                  <button
                    v-for="(c, i) in palette"
                    :key="c"
                    type="button"
                    :aria-label="`Цвет ${i + 1}`"
                    :disabled="used.has(c)"
                    :aria-pressed="color === c"
                    :style="{ backgroundColor: c }"
                    @click="color = c"
                  >
                    <Check v-if="color === c" />
                  </button>
                  <ColorStudio v-model="color" :used="used" />
                </div>
              </fieldset>
              <p v-if="used.has(color)" role="alert">Этот цвет занят. Выберите другой.</p>
              <fieldset>
                <legend>Флаг</legend>
                <div class="flags">
                  <button
                    v-for="(title, f) in flags"
                    :key="f"
                    type="button"
                    :aria-label="title"
                    :aria-pressed="f === flag"
                    @click="flag = f"
                  >
                    <FlagMark :color="color" :pattern="f" />
                  </button>
                </div>
              </fieldset>
              <div class="res start">
                <span><Coins />{{ current.ruin ? 400 : 600 }}</span><span><Wheat />120</span
                ><span><Factory />40</span>
              </div>
              <button
                type="submit"
                class="primary"
                :disabled="locked || busy || used.has(color) || name.trim().length < 2"
              >
                {{ current.ruin ? "Восстановить за 200 золота" : "Основать город" }}
              </button>
              <p v-if="!locked && !used.has(color) && name.trim().length < 2" class="hint">
                Введите название страны (от 2 символов), чтобы основать столицу.
              </p>
            </form>
            <template v-else-if="country && current.ownerId === country.id">
              <div class="res local">
                <span title="Население"><Users />{{ current.population }}</span
                ><span title="Гарнизон"><Shield />{{ current.soldiers }}</span
                ><span title="Счастье"><Smile />{{ amount(country.happiness) }}%</span>
              </div>
              <div class="quick">
                <button type="button" @click="showSection('Провинции')">Земли</button
                ><button type="button" @click="showSection('Гарнизон')">Гарнизон</button
                ><button type="button" @click="showSection('Исследования')">Исследования</button>
              </div>
              <h2 class="row">
                Постройки <small>{{ current.buildings?.length }} из {{ slots }}</small>
              </h2>
              <div class="slots" :style="{ gridTemplateColumns: `repeat(${slots},1fr)` }">
                <div v-for="n in slots" :key="n">
                  <template v-if="current.buildings?.[n - 1]"
                    ><component :is="catalog[current.buildings[n - 1]][0]" />{{
                      catalog[current.buildings[n - 1]][1]
                    }}</template
                  ><span v-else>Свободно</span>
                </div>
              </div>
              <h2 v-if="offers?.length">Строительство</h2>
              <div v-if="offers?.length" class="build-grid">
                <button
                  type="button"
                  class="building"
                  v-for="o in offers"
                  :key="o.building"
                  :disabled="locked || busy || !!o.blocked"
                  :title="
                    o.blocked
                      ? blocked[o.blocked]
                      : `${catalog[o.building][1]} — ${catalog[o.building][2]}`
                  "
                  @click="build(o.building)"
                >
                  <component :is="catalog[o.building][0]" :size="19" /><span
                    >{{ catalog[o.building][1]
                    }}<small>{{ o.blocked ? blocked[o.blocked] : catalog[o.building][2] }}</small></span
                  ><b>{{ amount(o.cost) }} <Coins :size="12" /></b>
                </button>
              </div>
            </template>
            <template v-else>
              <h2 v-if="!current.ruin">{{ current.ownerName ?? "Свободная земля" }}</h2>
              <p v-if="!current.ruin || (state.founded && !country)">
                {{
                  current.ownerName
                    ? "У этой провинции уже есть владелец."
                    : state.founded
                      ? "Вы уже основали страну в этом сезоне. Во вкладке «Вступить» можно выбрать другую."
                      : current.colony
                        ? "Землю осваивают переселенцы."
                        : "Строить можно на своей территории."
                }}
              </p>
              <p v-if="current.ownerId && (country || state.final)">
                Гарнизон ·
                {{ current.intel ?? [current.soldiers, current.tanks, current.cruisers].join(" / ") }}
              </p>
              <button
                type="button"
                class="light"
                v-if="country"
                @click="
                  showSection(state.tech?.underground || !current.ownerId ? 'Провинции' : 'Гарнизон')
                "
              >
                {{
                  state.tech?.underground
                    ? "Сопротивление"
                    : current.ownerId
                      ? "Приказы"
                      : current.ruin
                        ? "Восстановление города"
                        : "Освоение земли"
                }}
              </button>
              <button
                type="button"
                class="primary"
                v-if="country?.capitalId"
                @click="selected = country.capitalId"
              >
                <Castle />В столицу
              </button>
            </template>
          </template>
          <template v-else-if="country && tab === 'Казна'">
            <h1>Казна</h1>
            <p v-if="state.seasonEndTick && !state.final" class="hint">
              Сезон: день <b>{{ state.tick }}</b> из <b>{{ state.seasonEndTick }}</b>
            </p>
            <template v-if="!state.tech?.underground && !state.final">
              <h2>Личное действие дня</h2>
              <template v-if="state.canCitizenAction">
                <p class="hint">Доступно каждому участнику страны 1 раз за игровой день.</p>
                <button
                  type="button"
                  class="building"
                  :disabled="locked || busy"
                  @click="citizenAction('work')"
                >
                  <Coins /><span>Субботник<small>+20 золота, +5 еды, +1% счастья</small></span>
                </button>
                <button
                  type="button"
                  class="building"
                  :disabled="locked || busy"
                  @click="citizenAction('festival')"
                >
                  <Smile /><span>Народный праздник<small>+3% счастья стране</small></span>
                </button>
                <button
                  type="button"
                  class="building"
                  :disabled="locked || busy"
                  @click="citizenAction('mobilize')"
                >
                  <Shield /><span>Ополчение<small>+100 прогресса найма (или +2% счастья)</small></span>
                </button>
              </template>
              <p v-else class="hint">
                Личное действие на сегодня выполнено — обновится после следующего расчёта.
              </p>
            </template>
            <template v-if="state.forecast && !state.final && !state.tech?.underground">
              <h2>Прогноз на день {{ state.tick + 1 }}</h2>
              <p v-if="state.forecast.starving" role="alert">Еды не хватит — начнётся голод!</p>
              <p v-if="state.forecast.shortage" role="alert">
                Не хватит промышленности — техника и ПВО отключатся.
              </p>
              <div class="ledger forecast">
                <div class="row">
                  <span>Золото</span>
                  <b :class="{ neg: state.forecast.goldDelta < 0 }">{{
                    amount(state.forecast.goldDelta, true)
                  }}</b>
                </div>
                <div class="row">
                  <span>Провизия</span>
                  <b :class="{ neg: state.forecast.foodDelta < 0 }">{{
                    amount(state.forecast.foodDelta, true)
                  }}</b>
                </div>
                <div class="row">
                  <span>Промышленность</span>
                  <b :class="{ neg: state.forecast.industryDelta < 0 }">{{
                    amount(state.forecast.industryDelta, true)
                  }}</b>
                </div>
              </div>
            </template>
            <template v-if="report">
              <h2>Итоги дня {{ report.tick }}</h2>
              <p v-if="report.starving" role="alert">Не хватило еды. Часть пехоты покинула город.</p>
              <div class="ledger">
                <div v-for="(n, k) in ledger" :key="k" class="row">
                  <span>{{ k }}</span><b>{{ amount(n, true) }}</b>
                </div>
              </div>
            </template>
            <p v-else>Первый отчёт появится после смены дня.</p>
            <form v-if="state.role === 'owner' && !state.tech?.underground" @submit.prevent="policy">
              <div class="row tax-label">Налог <b>{{ tax }}%</b></div>
              <GameSlider label="Налог" :max="50" :step="0.5" v-model="tax" />
              <button
                type="button"
                class="switch"
                role="switch"
                :aria-checked="open"
                @click="open = !open"
              >
                <i></i>Открытые границы
              </button>
              <button
                type="submit"
                class="primary"
                :disabled="
                  locked || busy || (tax * 100 === country.taxRate && open === country.bordersOpen)
                "
              >
                Сохранить
              </button>
            </form>
          </template>
          <MarketView
            v-else-if="country && tab === 'Биржа'"
            :paused="
              locked ||
              !!state.tech?.underground ||
              !['owner', 'minister_economy'].includes(state.role ?? '')
            "
            :country="country"
            @refresh="load()"
          />
          <CampaignView
            v-else
            :key="tab + section"
            :initial="tab === 'Вступить' ? 'Вступить' : section"
            :state="state"
            :current="current"
            :unread-chat="unreadChat"
            @refresh="load()"
            @locate="locate"
            @open-profile="openProfile"
            @chat-seen="markChatSeen"
          />
        </div>
      </div>
    </ProvinceSheet>
    <nav v-show="!full" class="bottom-dock" aria-label="Разделы игры">
      <button
        v-for="t in tabs"
        :key="t"
        type="button"
        :aria-pressed="tab === t"
        @click="
          section = '';
          tab = t;
        "
      >
        <component :is="tabIcons[t] ?? Globe" :size="19" :stroke-width="1.8" />
        <span>{{ t }}</span>
        <i v-if="t === 'Мир' && unreadChat" class="unread-dot" aria-hidden="true" />
      </button>
    </nav>
  </main>
  <div class="loading" v-else>
    {{ error || "Открываем карту…" }}
    <button type="button" v-if="error" @click="load()">Повторить</button>
  </div>
  <WikiModal v-if="wiki" @close="wiki = false" />
  <HostControlModal
    v-if="hostPanel && state && currentRoomCode"
    :code="currentRoomCode"
    :state="state"
    @close="hostPanel = false"
    @updated="load()"
  />
  <ProfileModal
    v-if="profileActorId > 0"
    :actor-id="profileActorId"
    :me="me"
    @close="profileActorId = 0"
    @logout="logout"
    @toggle-notify="
      (v: boolean) => {
        if (me) me = { ...me, notifyDm: v };
      }
    "
  />
</template>
