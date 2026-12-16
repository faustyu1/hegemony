<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { amount, type Model } from "./api";
import { useSession } from "./campaign";
import GameSelect from "./ui/GameSelect.vue";

defineProps<{ trade: boolean }>();
const g = useSession();
const me = computed(() => g.state.country?.id ?? 0);
const leader = computed(() => g.state.role === "owner");
const envoy = computed(() => leader.value || g.state.role === "minister_foreign");
const target = ref(0),
  name = ref(""),
  tag = ref(""),
  donation = ref(10);
const countries = computed(() => g.ranking.countries.filter((c) => c.id !== me.value && !c.underground));
watch(
  countries,
  (list) => {
    if (!list.some((c) => c.id === target.value))
      target.value = list.find((c) => c.id === g.current.ownerId)?.id ?? list[0]?.id ?? 0;
  },
  { immediate: true },
);
const alliance = computed(() => g.relations.alliances.find((a) => a.members.includes(me.value)));
const pactNames = { war: "Война", nap: "Ненападение", peace: "Мир", trade_route: "Торговый путь" };
const pact = ref<"nap8" | "nap16" | "trade_route" | "war" | "peace">("nap8");
const pactOptions = [
  { id: "nap8", name: "Ненападение · 8 дней" },
  { id: "nap16", name: "Ненападение · 16 дней" },
  { id: "trade_route", name: "Торговый путь" },
  { id: "peace", name: "Предложить мир" },
  { id: "war", name: "Объявить войну" },
] as const;
async function propose() {
  const kind = pact.value,
    countryId = target.value;
  await g.send(
    "/pacts",
    kind === "nap8" || kind === "nap16"
      ? { countryId, kind: "nap", ticks: kind === "nap8" ? 8 : 16 }
      : { countryId, kind },
    kind === "war" ? `Объявить войну стране «${g.name(countryId)}»?` : undefined,
  );
}
type Resource = Model["Asset"]["resource"];
const assets = [
  { id: "gold", name: "Золото" },
  { id: "food", name: "Еда" },
  { id: "industry", name: "Промышленность" },
] as const;
const tradeKind = ref<"goods" | "lease">("goods");
const give = ref<Resource>("food"),
  receive = ref<Resource>("gold"),
  qty = ref(10);
const equivalent = computed(
  () =>
    (Math.round(qty.value * 100) * (give.value === "industry" ? 3 : 1)) /
    (receive.value === "industry" ? 3 : 1),
);
const names = { gold: "золота", food: "еды", industry: "пром." };
const land = ref(g.state.country?.capitalId ?? 0),
  days = ref(1),
  units = ref({ soldiers: 1, tanks: 0, cruisers: 0 });
const cost = computed(
  () =>
    (units.value.soldiers * 400 + units.value.tanks * 2500 + units.value.cruisers * 4000) * days.value,
);
function asset(a: Model["Asset"]) {
  return `${amount(a.amount)} ${names[a.resource]}`;
}
function terms(t: Model["Contract"]) {
  return "give" in t
    ? `${asset(t.give)} → ${asset(t.receive)}`
    : "Аренда на " +
        t.ticks +
        " дн. · " +
        amount(t.gold) +
        " золота · " +
        [t.units.soldiers, t.units.tanks, t.units.cruisers].join(" / ");
}
function offer() {
  const countryId = target.value;
  const data: Model["Contract"] =
    tradeKind.value === "goods"
      ? {
          countryId,
          give: { resource: give.value, amount: Math.round(qty.value * 100) },
          receive: { resource: receive.value, amount: equivalent.value },
        }
      : { countryId, units: units.value, gold: cost.value, ticks: days.value, provinceId: land.value };
  return g.send("/market/contracts", data, `${terms(data)}. Предложить стране «${g.name(countryId)}»?`);
}
const unitNames = { soldiers: "Пехота", tanks: "Танки", cruisers: "Флот" };
</script>
<template>
  <template v-if="countries.length">
    <div class="field">
      Страна<GameSelect label="Страна" :options="countries" searchable v-model="target" />
    </div>
  </template>
  <p v-else>В мире пока нет других стран.</p>
  <template v-if="trade">
    <form v-if="target && (envoy || g.state.role === 'minister_economy')" @submit.prevent="offer">
      <GameSelect
        label="Вид договора"
        :options="
          [
            { id: 'goods', name: 'Обмен ресурсами' },
            { id: 'lease', name: 'Аренда союзнику' },
          ] as const
        "
        v-model="tradeKind"
      />
      <template v-if="tradeKind === 'goods'">
        <div class="field">Отдать<GameSelect label="Отдать" :options="assets" v-model="give" /></div>
        <label
          >Количество<input
            type="number"
            v-model.number="qty"
            min="0.01"
            max="300"
            step="0.01"
            required
          ></label
        >
        <div class="field">
          Получить<GameSelect label="Получить" :options="assets" v-model="receive" />
        </div>
        <p v-if="give === receive">Выберите разные ресурсы.</p>
        <p v-else-if="Number.isInteger(equivalent)">
          Встречный платёж — {{ amount(equivalent) }} {{ names[receive] }}. Комиссия 5% удерживается из
          золота. При бартере её платит получатель предложения.
        </p>
        <p v-else>Выберите количество, кратное трём сотым.</p>
      </template>
      <template v-else>
        <GameSelect
          label="Откуда"
          :options="g.state.provinces.filter((p) => p.ownerId === me)"
          v-model="land"
        />
        <div class="row">
          <label v-for="(label, k) in unitNames" :key="k"
            >{{ label
            }}<input
              type="number"
              min="0"
              :max="g.state.provinces[land - 1]?.ready?.[k] ?? 0"
              required
              v-model.number="units[k]"
            ></label
          >
        </div>
        <label>Дней<input type="number" min="1" max="8" required v-model.number="days"></label>
        <p>Плата {{ amount(cost) }} золота. Комиссия 5%.</p>
      </template>
      <button
        class="primary"
        type="submit"
        :disabled="
          g.locked || (tradeKind === 'goods' ? give === receive || !Number.isInteger(equivalent) : !cost)
        "
      >
        Предложить договор
      </button>
    </form>
    <h2>Предложения</h2>
    <p v-if="!g.contracts.length">Открытых предложений нет.</p>
    <div class="entry" v-for="c in g.contracts" :key="c.id">
      <b>{{ g.name(c.authorId) }} → {{ g.name(c.terms.countryId) }}</b>
      <p>{{ terms(c.terms) }}</p>
      <small>До дня {{ c.expiresTick }}</small>
      <div class="row">
        <button
          class="light"
          type="button"
          :disabled="g.locked"
          v-if="c.authorId !== me"
          @click="
            g.send(
              `/market/contracts/${c.id}/decision`,
              { action: 'accept' },
              'Подтвердить договор с комиссией 5%?',
            )
          "
        >
          Принять
        </button><button
          type="button"
          :disabled="g.locked"
          @click="
            g.send(`/market/contracts/${c.id}/decision`, {
              action: c.authorId === me ? 'cancel' : 'reject',
            })
          "
        >
          {{ c.authorId === me ? "Отозвать" : "Отклонить" }}
        </button>
      </div>
    </div>
  </template>
  <template v-else>
    <template v-if="target && envoy">
      <GameSelect label="Отношения" :options="pactOptions" v-model="pact" />
      <button
        class="primary"
        type="button"
        :disabled="g.locked || (pact === 'war' && !leader)"
        @click="propose"
      >
        {{ pact === "war" ? "Объявить войну" : "Отправить предложение" }}
      </button>
    </template>
    <template v-for="p in g.relations.pacts.filter((p) => p.a === me || p.b === me)" :key="p.id">
      <div class="entry">
        <b>{{ pactNames[p.kind] }} · {{ g.name(p.a === me ? p.b : p.a) }}</b
        ><small
          >{{
            p.status === "pending"
              ? "Ожидает решения"
              : p.status === "suspended"
                ? "Приостановлен"
                : "Действует"
          }} {{ p.expiresTick ? `до дня ${p.expiresTick}` : "" }}
          {{ p.ticks ? `· срок ${p.ticks} дн.` : "" }}</small
        >
        <div v-if="p.status === 'pending' && envoy" class="row">
          <button
            type="button"
            class="light"
            :disabled="g.locked"
            v-if="p.b === me"
            @click="g.send(`/pacts/${p.id}/decision`, { action: 'accept' })"
          >
            Принять
          </button>
          <button
            type="button"
            :disabled="g.locked"
            @click="g.send(`/pacts/${p.id}/decision`, { action: p.a === me ? 'withdraw' : 'reject' })"
          >
            {{ p.a === me ? "Отозвать" : "Отклонить" }}
          </button>
        </div>
        <button
          type="button"
          v-else-if="p.kind === 'trade_route' && envoy"
          :disabled="g.locked"
          @click="g.send(`/pacts/${p.id}/decision`, { action: 'terminate' })"
        >
          Разорвать соглашение
        </button>
      </div>
    </template>
    <h2>Альянс</h2>
    <template v-if="alliance">
      <b>{{ alliance.name }} · {{ alliance.tag }}</b>
      <p>В фонде {{ amount(alliance.fund) }} золота на содержание казарм во время войны.</p>
      <div v-for="id in alliance.members" :key="id" class="entry row">
        <span>{{ g.name(id) }}<small v-if="id === alliance.leaderId">Лидер</small></span>
        <button
          type="button"
          class="danger"
          v-if="leader && (me === id || me === alliance.leaderId)"
          :disabled="g.locked"
          @click="g.send('/alliance/members', { countryId: id }, 'Изменить состав альянса?')"
        >
          {{ id === me ? "Выйти" : "Исключить" }}
        </button>
      </div>
      <button
        type="button"
        class="light"
        v-if="envoy && alliance.leaderId === me && target && !alliance.members.includes(target)"
        :disabled="g.locked"
        @click="g.send('/alliance/invitations', { countryId: target })"
      >
        Пригласить · {{ g.name(target) }}
      </button>
      <form
        v-if="leader"
        @submit.prevent="
          g.send(
            '/alliance/deposits',
            { gold: Math.round(donation * 100) },
            'Внести золото в общий фонд?',
          )
        "
      >
        <label>Взнос<input type="number" min="1" max="300" required v-model.number="donation"></label
        ><button class="primary" :disabled="g.locked" type="submit">Внести в фонд</button>
      </form>
    </template>
    <template v-else-if="leader">
      <div class="entry" v-for="i in g.relations.invitations" :key="i.id">
        Приглашение · {{ g.relations.alliances.find((a) => a.id === i.allianceId)?.name }}
        <div class="row">
          <button
            type="button"
            v-for="accept in [true, false]"
            :key="String(accept)"
            :disabled="g.locked"
            @click="g.send(`/alliance/invitations/${i.id}/decision`, { accept })"
          >
            {{ accept ? "Принять" : "Отклонить" }}
          </button>
        </div>
      </div>
      <form @submit.prevent="g.send('/alliances', { name, tag }, 'Создать альянс за 1 000 золота?')">
        <label>Название<input v-model="name" required minlength="2" maxlength="64"></label
        ><label>Тег<input v-model="tag" required maxlength="8"></label>
        <button type="submit" class="primary" :disabled="g.locked">Создать за 1 000 золота</button>
      </form>
    </template>
  </template>
</template>
