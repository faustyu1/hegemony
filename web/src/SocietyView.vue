<script setup lang="ts">
import { BarChart2, Send } from "@lucide/vue";
import { computed, nextTick, onMounted, ref, watch } from "vue";
import type { Model } from "./api";
import { roles, useSession } from "./campaign";
import GameSelect from "./ui/GameSelect.vue";

const props = defineProps<{ chat: boolean }>();
const g = useSession();
const team = computed(() => g.council);
const owner = computed(() => g.state.role === "owner");
const diplomat = computed(() => owner.value || g.state.role === "minister_foreign");
const roleList = (Object.keys(roles) as Model["Role"][]).map((id) => ({ id, name: roles[id] }));
const benefits: Record<Model["Role"], string> = {
  owner: "Лимит земель +1",
  minister_economy: "+15 золота, банки и заводы +10%",
  general: "+15 золота, найм и оборона +15%",
  minister_foreign: "+15 золота, два маршрута, колонии дешевле на 15%",
  citizen: "+15 золота в казну",
};
const member = ref(0),
  role = ref<Model["Role"]>("citizen");
const body = ref(""),
  poll = ref(false),
  code = ref(new URLSearchParams(location.search).get("join") ?? ""),
  copied = ref("");
const feedEl = ref<HTMLElement>();
const brokenAvatars = ref<Record<number, boolean>>({});
const orderedMessages = computed(() => [...(team.value?.messages ?? [])].reverse());

function scrollBottom(smooth = false) {
  nextTick(() => {
    const el = feedEl.value;
    if (!el) return;
    el.scrollTo({ top: el.scrollHeight, behavior: smooth ? "smooth" : "instant" });
  });
}

function authorColor(actor: number): string {
  const colors = ["#2b6f75", "#9d4e3d", "#566396", "#874a69", "#3f7d58", "#9a6c1f"];
  return colors[Math.abs(actor) % colors.length];
}

function authorLabel(m: { actor: number; authorName?: string }): string {
  return m.authorName || `Игрок №${m.actor}`;
}

function authorInitial(m: { actor: number; authorName?: string }): string {
  const label = authorLabel(m).replace(/^@/, "");
  return (label[0] ?? "?").toUpperCase();
}

function votePct(count: number, yes: number, no: number): number {
  const total = yes + no;
  return total > 0 ? Math.round((count / total) * 100) : 0;
}

watch(
  () => [props.chat, team.value?.messages.length, team.value?.messages[0]?.id],
  () => {
    if (props.chat) scrollBottom(false);
  },
);

onMounted(() => {
  if (props.chat) scrollBottom(false);
});

async function post() {
  if (!body.value.trim()) return;
  if (await g.send("/country/messages", { body: body.value.trim(), poll: poll.value })) {
    body.value = "";
    poll.value = false;
    scrollBottom(true);
  }
}
async function copy(key: string) {
  const room = new URLSearchParams(location.search).get("room");
  const url = new URL("/", location.origin);
  if (room) url.searchParams.set("room", room);
  url.searchParams.set("join", key);
  try {
    await navigator.clipboard.writeText(url.href);
    copied.value = "Ссылка скопирована";
  } catch {
    copied.value = url.href;
  }
}
const choices = ["yes", "no"] as const;
</script>
<template>
  <template v-if="!g.state.country">
    <form @submit.prevent="g.send('/country/join', { code: code.trim() })">
      <label
        >Код приглашения<input
          maxlength="37"
          v-model="code"
          placeholder="Код от правителя"
          required
        ></label
      >
      <button type="submit" class="primary" :disabled="g.locked || !code.trim()">
        Вступить по приглашению
      </button>
    </form>
    <h2>Открытый набор</h2>
    <p v-if="!g.ranking.countries.some((c) => c.recruiting)">Открытых наборов пока нет.</p>
    <div v-for="c in g.ranking.countries.filter((c) => c.recruiting)" :key="c.id" class="entry row">
      <b>{{ c.name }}</b
      ><button
        type="button"
        class="light"
        :disabled="g.locked"
        @click="g.send('/applications', { countryId: c.id })"
      >
        Подать заявку
      </button>
    </div>
  </template>
  <template v-else-if="team && chat">
    <div class="messenger">
      <div ref="feedEl" class="chat-feed">
        <p v-if="!orderedMessages.length" class="chat-empty">
          Сообщений пока нет. Напишите союзникам по стране или создайте опрос.
        </p>
        <div
          v-for="m in orderedMessages"
          :key="m.id"
          class="msg-row"
          :class="{ mine: m.actor === team.me }"
        >
          <button
            v-if="m.actor !== team.me"
            type="button"
            class="msg-avatar"
            :style="{ background: authorColor(m.actor) }"
            :title="`Профиль ${authorLabel(m)}`"
            @click="g.openProfile(m.actor)"
          >
            <img
              v-if="m.authorAvatar && !brokenAvatars[m.actor]"
              :src="m.authorAvatar"
              alt=""
              class="msg-avatar-img"
              @error="brokenAvatars[m.actor] = true"
            >
            <template v-else>{{ authorInitial(m) }}</template>
          </button>
          <div class="msg-bubble" :class="{ mine: m.actor === team.me, poll: m.poll }">
            <button
              v-if="m.actor !== team.me"
              type="button"
              class="msg-author"
              :style="{ color: authorColor(m.actor) }"
              @click="g.openProfile(m.actor)"
            >
              {{ authorLabel(m) }}
            </button>
            <div v-if="m.poll" class="msg-poll-tag">Опрос на 8 дней</div>
            <div class="msg-text">{{ m.body }}</div>
            <div v-if="m.poll" class="msg-poll-opts">
              <button
                type="button"
                v-for="v in choices"
                :key="v"
                class="poll-opt"
                :class="{ chosen: v === m.vote }"
                :aria-pressed="v === m.vote"
                :disabled="g.locked || g.state.tick >= m.tick + 8"
                @click="g.send(`/country/messages/${m.id}/vote`, { yes: v === 'yes' })"
              >
                <span class="poll-bar" :style="{ width: `${votePct(m[v], m.yes, m.no)}%` }" />
                <span class="poll-label">{{ v === "yes" ? "За" : "Против" }}</span>
                <b class="poll-count">{{ m[v] }}</b>
              </button>
            </div>
            <div class="msg-time">День {{ m.tick }}</div>
          </div>
        </div>
      </div>

      <form class="chat-composer" @submit.prevent="post">
        <button
          type="button"
          class="comp-poll"
          :class="{ active: poll }"
          :aria-pressed="poll"
          title="Оформить как опрос"
          aria-label="Опрос"
          @click="poll = !poll"
        >
          <BarChart2 :size="18" />
        </button>
        <input
          v-model="body"
          type="text"
          maxlength="500"
          :placeholder="poll ? 'Вопрос для опроса…' : 'Сообщение…'"
          autocomplete="off"
          required
        >
        <button
          type="submit"
          class="comp-send"
          :disabled="g.locked || !body.trim()"
          title="Отправить"
          aria-label="Отправить"
        >
          <Send :size="17" />
        </button>
      </form>
    </div>
  </template>
  <template v-else-if="team">
    <p>
      Ваш пост — {{ roles[g.state.role ?? "citizen"] }}. Активны
      {{ team.members.filter((m) => m.active).length }} из {{ team.members.length }}.
    </p>
    <div v-for="m in team.members" :key="m.id" class="entry">
      <div class="row">
        <span
          ><button type="button" class="link-name" @click="g.openProfile(m.id)">{{ m.name }}</button
          ><small
            >{{ roles[m.role] }} · {{ m.active ? benefits[m.role] : "Бонус приостановлен" }}</small
          ></span
        >
        <button
          type="button"
          class="light"
          v-if="owner && m.id !== team.me"
          @click="
            member = member === m.id ? 0 : m.id;
            role = m.role;
          "
        >
          Должность
        </button>
      </div>
      <template v-if="member === m.id && owner"
        ><GameSelect label="Должность" :options="roleList" v-model="role" /><button
          type="button"
          class="primary"
          :disabled="g.locked || role === m.role"
          @click="
            g.send(
              `/members/${m.id}/role`,
              { role },
              role === 'owner' ? 'Передать власть этому участнику?' : undefined,
            )
          "
        >
          Назначить
        </button></template
      >
    </div>
    <template v-if="diplomat">
      <h2>Набор</h2>
      <button
        class="switch"
        type="button"
        role="switch"
        :aria-checked="team.recruiting"
        :disabled="!owner || g.locked"
        @click="g.send('/country/recruiting', { open: !team.recruiting })"
      >
        <i />Принимать заявки
      </button>
      <div v-for="a in team.applications" :key="a.id" class="entry">
        {{ a.playerName }} · до дня
        {{ a.expiresTick }}
        <div class="row">
          <button
            type="button"
            class="light"
            v-for="accept in [true, false]"
            :key="String(accept)"
            :disabled="g.locked"
            @click="g.send(`/applications/${a.id}/decision`, { accept })"
          >
            {{ accept ? "Принять" : "Отклонить" }}
          </button>
        </div>
      </div>
      <button
        type="button"
        class="primary"
        :disabled="g.locked"
        @click="g.send('/country/invites', { uses: 10 })"
      >
        Создать приглашение
      </button>
      <small>Действует сутки для 10 вступлений.</small>
      <p v-if="copied">{{ copied }}</p>
      <div v-for="i in team.invites" :key="i.code" class="entry">
        <code>{{ i.code }}</code>
        <div class="row">
          <button type="button" class="light" @click="copy(i.code)">Ссылка · {{ i.usesLeft }}</button
          ><button
            type="button"
            :disabled="g.locked"
            @click="g.send('/country/invites/revoke', { code: i.code })"
          >
            Отозвать
          </button>
        </div>
      </div>
    </template>
    <button
      type="button"
      class="danger"
      :disabled="g.locked"
      @click="
        g.send(
          '/country/membership',
          { action: owner ? 'dissolve' : 'leave' },
          owner ? 'Распустить страну? Все земли и ресурсы будут потеряны.' : 'Покинуть страну?',
        )
      "
    >
      {{ owner ? "Распустить страну" : "Покинуть страну" }}
    </button>
  </template>
</template>

<style scoped>
.messenger {
  display: flex;
  flex-direction: column;
  height: min(560px, calc(100dvh - 210px));
  min-height: 320px;
  border-radius: 12px;
  border: 1px solid #163c4120;
  background: #f2efe2;
  overflow: hidden;
}
.chat-feed {
  flex: 1;
  overflow-y: auto;
  padding: 12px 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.chat-empty {
  margin: auto;
  text-align: center;
  font-size: 13px;
  color: var(--muted);
  max-width: 240px;
  line-height: 1.45;
}
.msg-row {
  display: flex;
  align-items: flex-end;
  gap: 7px;
  max-width: 90%;
}
.msg-row.mine {
  align-self: flex-end;
  flex-direction: row-reverse;
}
.msg-avatar {
  width: 26px;
  height: 26px;
  min-height: 26px;
  padding: 0;
  border-radius: 50%;
  overflow: hidden;
  flex-shrink: 0;
  color: #faf8ef;
  font-size: 12px;
  font-weight: 700;
  display: grid;
  place-items: center;
}
.msg-bubble {
  padding: 8px 11px 6px;
  border-radius: 14px 14px 14px 4px;
  background: #fffdf6;
  border: 1px solid #163c411a;
  color: var(--ink);
  font-size: 13.5px;
  line-height: 1.38;
  word-break: break-word;
  box-shadow: 0 1px 2px #1034430d;
}
.msg-bubble.mine {
  border-radius: 14px 14px 4px 14px;
  background: var(--ink);
  border-color: var(--ink);
  color: var(--paper);
}
.msg-avatar-img {
  width: 100%;
  height: 100%;
  object-fit: cover;
  display: block;
}
.msg-author {
  font-size: 11.5px;
  font-weight: 700;
  margin-bottom: 2px;
  padding: 0;
  min-height: auto;
  display: block;
}
.msg-author:hover,
.link-name:hover {
  text-decoration: underline;
}
.link-name {
  padding: 0;
  min-height: auto;
  font-weight: 600;
  color: inherit;
}
.msg-poll-tag {
  font-size: 10.5px;
  font-weight: 700;
  text-transform: uppercase;
  letter-spacing: 0.05em;
  color: #b77b1a;
  margin-bottom: 2px;
}
.msg-bubble.mine .msg-poll-tag {
  color: var(--gold);
}
.msg-poll-opts {
  display: flex;
  flex-direction: column;
  gap: 5px;
  margin-top: 8px;
  min-width: 170px;
}
.poll-opt {
  position: relative;
  overflow: hidden;
  width: 100%;
  min-height: 32px;
  padding: 5px 10px;
  border-radius: 8px;
  background: #163c4110;
  color: inherit;
  font-size: 12.5px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  text-align: left;
  border: 1px solid #163c4118;
}
.msg-bubble.mine .poll-opt {
  background: #ffffff18;
  border-color: #ffffff28;
}
.poll-opt.chosen {
  border-color: #1e7a64;
  font-weight: 600;
}
.msg-bubble.mine .poll-opt.chosen {
  border-color: var(--gold);
}
.poll-bar {
  position: absolute;
  inset: 0 auto 0 0;
  background: #1e7a6428;
  pointer-events: none;
  transition: width 0.2s;
}
.msg-bubble.mine .poll-bar {
  background: #f4c96838;
}
.poll-label,
.poll-count {
  position: relative;
  z-index: 1;
}
.msg-time {
  margin-top: 3px;
  font-size: 10px;
  color: var(--muted);
  text-align: right;
}
.msg-bubble.mine .msg-time {
  color: #b9d4cf;
}
.chat-composer {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px;
  background: #fffdf6;
  border-top: 1px solid #163c411c;
}
.chat-composer input {
  flex: 1;
  min-width: 0;
  height: 38px;
  padding: 0 12px;
  border-radius: 19px;
  border: 1px solid #163c4128;
  background: #f7f4e9;
  font-size: 14px;
  color: var(--ink);
}
.chat-composer input:focus {
  outline: none;
  border-color: var(--ink);
  background: #fff;
}
.comp-poll,
.comp-send {
  width: 38px;
  height: 38px;
  min-height: 38px;
  border-radius: 50%;
  flex-shrink: 0;
  color: var(--ink);
  background: #163c4110;
}
.comp-poll.active {
  background: #f4c96866;
  color: #5a3a06;
}
.comp-send {
  background: var(--ink);
  color: var(--paper);
}
.comp-send:disabled {
  opacity: 0.4;
}
</style>
