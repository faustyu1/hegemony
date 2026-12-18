<script setup lang="ts">
import {
  ArrowLeft,
  BookOpen,
  ChevronRight,
  Compass,
  Film,
  Globe,
  Handshake,
  MessagesSquare,
  ScrollText,
  Shield,
  Trophy,
  Users,
} from "@lucide/vue";
import { computed, nextTick, provide, reactive, ref, shallowRef, watch } from "vue";
import {
  type Commands,
  type Council,
  command,
  type Leaderboard,
  type Model,
  type Province,
  request,
  type State,
} from "./api";
import { events, sessionKey } from "./campaign";
import ForeignView from "./ForeignView.vue";
import ProvinceActions from "./ProvinceActions.vue";
import ResearchView from "./ResearchView.vue";
import SocietyView from "./SocietyView.vue";
import TimelapseModal from "./TimelapseModal.vue";
import GameDialog from "./ui/GameDialog.vue";

const props = defineProps<{
  state: State;
  current: Province;
  initial: string;
  unreadChat?: boolean;
}>();
const emit = defineEmits<{
  refresh: [];
  locate: [id: number];
  openProfile: [actorId: number];
  chatSeen: [];
}>();
const section = ref(props.initial);
const timelapseOpen = ref(false);
const board = shallowRef<Leaderboard>({ countries: [], alliances: [], final: false });
const council = shallowRef<Council>();
const relations = shallowRef<Model["Relations"]>({ alliances: [], pacts: [], invitations: [] });
const contracts = shallowRef<Model["ContractList"]["items"]>([]);
const error = ref(""),
  notice = ref(""),
  busy = ref(false);
const confirmation = shallowRef<{ text: string; done: (ok: boolean) => void }>();
const root = ref<HTMLElement>();
const locked = computed(() => busy.value || props.state.clock.phase !== "day" || props.state.final);
let version = 0;
async function refresh() {
  const counter = ++version;
  try {
    const [rank, rel, team, trade] = await Promise.all([
      request<Leaderboard>("/ranking"),
      request<Model["Relations"]>("/diplomacy"),
      props.state.country ? request<Council>("/country/council") : undefined,
      props.state.country ? request<Model["ContractList"]>("/market/contracts") : undefined,
    ]);
    if (counter !== version) return;
    board.value = rank;
    relations.value = rel;
    council.value = team;
    contracts.value = trade?.items ?? [];
  } catch {
    if (counter === version) error.value = "Не удалось обновить данные мира.";
  }
}
watch(() => props.state, refresh, { immediate: true });
watch(
  section,
  (v) => {
    if (v === "Чат") emit("chatSeen");
  },
  { immediate: true },
);
async function top() {
  await nextTick();
  root.value?.closest(".panel")?.scrollTo({ top: 0 });
}
watch(section, () => {
  error.value = "";
  notice.value = "";
  top();
});
async function send<P extends keyof Commands>(path: P, data: Commands[P], question?: string) {
  if (locked.value) return false;
  if (question) {
    const ok = await new Promise<boolean>((done) => {
      confirmation.value = { text: question, done };
    });
    confirmation.value = undefined;
    if (!ok || locked.value) return false;
  }
  busy.value = true;
  error.value = "";
  notice.value = "";
  try {
    await command(path, data);
    if (path === "/country/join" || path === "/country/membership") {
      history.replaceState(null, "", location.pathname);
      section.value = "Рейтинг";
    }
    emit("refresh");
    await refresh();
    notice.value =
      path === "/applications" ? "Заявка отправлена." : path === "/country/messages" ? "" : "Готово";
    return true;
  } catch (e) {
    error.value = (e as Error).message;
    top();
    return false;
  } finally {
    busy.value = false;
  }
}
function name(id: number) {
  return board.value.countries.find((c) => c.id === id)?.name ?? `Страна №${id}`;
}
provide(
  sessionKey,
  reactive({
    state: computed(() => props.state),
    current: computed(() => props.current),
    ranking: board,
    relations,
    council,
    contracts,
    locked,
    send,
    name,
    locate: (id: number) => emit("locate", id),
    openProfile: (actorId: number) => emit("openProfile", actorId),
  }),
);
const menu = computed(() => [
  {
    title: "Рейтинг",
    icon: Trophy,
    detail: props.state.final
      ? "Итоги сезона"
      : props.state.seasonEndTick
        ? `День ${props.state.tick} из ${props.state.seasonEndTick} · стран ${board.value.countries.length}`
        : `Стран в мире · ${board.value.countries.length}`,
  },
  {
    title: "События",
    icon: ScrollText,
    detail: events[props.state.event] || "Газета мира и сводка",
  },
  ...(props.state.country
    ? [
        {
          title: "Исследования",
          icon: BookOpen,
          detail: props.state.tech?.research
            ? `До дня ${props.state.tech.research.due}`
            : "Три ветки развития",
        },
        { title: "Провинции", icon: Compass, detail: props.current.name },
        { title: "Гарнизон", icon: Shield, detail: "Найм и приказы" },
        { title: "Совет", icon: Users, detail: "Участники и набор" },
        { title: "Чат", icon: MessagesSquare, detail: "Обсуждения и опросы" },
        { title: "Дипломатия", icon: Globe, detail: "Альянсы и пакты" },
        { title: "Договоры", icon: Handshake, detail: "Обмен и аренда" },
      ]
    : [{ title: "Вступить", icon: Users, detail: "Приглашение или заявка" }]),
]);
</script>
<template>
  <section ref="root" class="campaign">
    <div v-if="section" class="section-title">
      <button type="button" aria-label="Назад в мир" @click="section = ''"><ArrowLeft /></button>
      <h1>{{ section }}</h1>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-if="notice" role="status" class="feedback">{{ notice }}</p>
    <div :key="section" class="tab-body">
      <template v-if="!section">
        <h1>{{ state.final ? "Итоги сезона" : "Мир" }}</h1>
        <button
          type="button"
          class="building"
          v-for="item in menu"
          :key="item.title"
          @click="section = item.title"
        >
          <component :is="item.icon" /><span
            >{{ item.title
            }}<i v-if="item.title === 'Чат' && unreadChat" class="unread-dot inline" /><small>{{
              item.detail
            }}</small></span
          ><ChevronRight />
        </button>
      </template>
      <template v-else-if="section === 'Рейтинг'">
        <p v-if="board.final">Итоговые места зафиксированы.</p>
        <p v-else-if="state.seasonEndTick" class="hint">
          Финал сезона — на день <b>{{ state.seasonEndTick }}</b> (осталось
          {{ Math.max(0, state.seasonEndTick - state.tick) }} дн.).
        </p>
        <button
          v-if="state.tick >= 1 || board.final"
          type="button"
          class="light timelapse-btn"
          @click="timelapseOpen = true"
        >
          <Film :size="16" />Смотреть таймлапс карты
        </button>
        <p v-if="!board.countries.length">Пока никто не основал город.</p>
        <button
          type="button"
          class="building"
          v-for="c in board.countries"
          :key="c.id"
          :disabled="!c.capitalId"
          @click="emit('locate', c.capitalId)"
        >
          <b>{{ c.rank }}</b><i class="banner" :style="{ background: c.color }" /><span
            >{{ c.name
            }}<em v-if="c.isBot" class="bot-tag" :title="c.botStyle">{{
              c.botStyle ? `БОТ · ${c.botStyle}` : "БОТ"
            }}</em><small>{{
              c.underground
                ? "Подполье"
                : `${c.lands} зем.${c.hubs ? ` (${c.hubs} уз.)` : ""} · ${c.people} жит. · ${c.levels} иссл.`
            }}</small></span
          ><b>{{ c.points }}</b>
        </button>
        <template v-if="board.nominations?.length">
          <h2>Номинации сезона</h2>
          <div v-for="n in board.nominations" :key="n.title" class="entry row">
            <span class="nom-row">
              <i class="banner nom-banner" :style="{ background: n.color }" />
              <span>
                <b>{{ n.title }}</b>
                <small class="nom-country">{{ n.countryName }}</small>
              </span>
            </span>
            <b>{{ n.value }}</b>
          </div>
        </template>
        <h2 v-if="board.alliances.length">Альянсы</h2>
        <p class="row" v-for="a in board.alliances" :key="a.id">
          {{ a.rank }}. {{ a.name }} <b>{{ a.points }}</b>
        </p>
        <small
          >150 за землю (300 за Великий узел), 75 за исследование, 20 за здание и 5 за жителя.</small
        >
      </template>
      <template v-else-if="section === 'События'">
        <p v-if="state.event">{{ events[state.event] }} до конца дня {{ state.eventUntil }}</p>
        <h2>Газета мира</h2>
        <p v-if="!state.worldNews?.length">В мировой хронике пока тихо.</p>
        <div v-for="n in state.worldNews ?? []" :key="`w${n.id}`" class="entry">
          <small>День {{ n.tick }}</small>{{ n.body }}
        </div>
        <template v-if="state.country">
          <h2>Сводка страны</h2>
          <p v-if="!state.notices.length">Личных событий пока нет.</p>
          <div v-for="n in state.notices" :key="n.id" class="entry">
            <small>День {{ n.tick }}</small>{{ n.body }}
          </div>
        </template>
      </template>
      <ResearchView v-else-if="section === 'Исследования'" />
      <ProvinceActions
        v-else-if="section === 'Гарнизон' || section === 'Провинции'"
        :army="section === 'Гарнизон'"
      />
      <ForeignView
        v-else-if="section === 'Договоры' || section === 'Дипломатия'"
        :trade="section === 'Договоры'"
      />
      <SocietyView v-else :chat="section === 'Чат'" />
    </div>
  </section>
  <GameDialog v-if="confirmation" title="Подтверждение" @close="confirmation?.done(false)"
    ><p>{{ confirmation.text }}</p>
    <button class="primary" type="button" @click="confirmation.done(true)">
      Подтвердить
    </button></GameDialog
  >
  <TimelapseModal v-if="timelapseOpen" :provinces="state.provinces" @close="timelapseOpen = false" />
</template>
<style scoped>
.timelapse-btn {
  width: 100%;
  margin-bottom: 10px;
}
.nom-row {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}
.nom-banner {
  flex-shrink: 0;
}
.nom-country {
  display: block;
}
</style>
