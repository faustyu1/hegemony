<script setup lang="ts">
import { computed, ref } from "vue";
import type { Model } from "./api";
import { roles, useSession } from "./campaign";
import GameSelect from "./ui/GameSelect.vue";

defineProps<{ chat: boolean }>();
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
async function post() {
  if (await g.send("/country/messages", { body: body.value, poll: poll.value })) body.value = "";
}
async function copy(key: string) {
  const bot = g.state.botName;
  const url = bot ? new URL(`https://t.me/${bot}`) : new URL(location.pathname, location.origin);
  url.searchParams.set(bot ? "start" : "join", bot ? `join_${key}` : key);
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
    <form @submit.prevent="post">
      <label>{{ poll ? "Вопрос" : "Сообщение" }}<input maxlength="500" v-model="body" required></label>
      <button type="button" role="switch" class="switch" :aria-checked="poll" @click="poll = !poll">
        <i />Опрос на 8 дней
      </button>
      <button type="submit" class="primary" :disabled="g.locked || !body.trim()">Отправить</button>
    </form>
    <div v-for="m in team.messages" :key="m.id" class="entry">
      <small>Игрок №{{ m.actor }} · День {{ m.tick }}</small>{{ m.body }}
      <div class="row" v-if="m.poll">
        <button
          type="button"
          v-for="v in choices"
          :key="v"
          class="light"
          :aria-pressed="v === m.vote"
          :disabled="g.locked || g.state.tick >= m.tick + 8"
          @click="g.send(`/country/messages/${m.id}/vote`, { yes: v === 'yes' })"
        >
          {{ v === "yes" ? "За" : "Против" }} · {{ m[v] }}
        </button>
      </div>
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
          >{{ m.name
          }}<small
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
