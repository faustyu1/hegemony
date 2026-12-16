<script setup lang="ts">
import { computed, ref, watch } from "vue";
import type { Model } from "./api";
import { kinds, useSession } from "./campaign";
import GameSelect from "./ui/GameSelect.vue";

const props = defineProps<{ army: boolean }>();
const g = useSession();
const own = computed(() => g.state.country?.id);
const controllable = computed(() =>
  g.state.provinces.filter(
    (p) =>
      p.ownerId === own.value ||
      g.state.groups.some((f) => f.controller === own.value && f.province === p.id),
  ),
);
const from = ref(0),
  to = ref(0);
const fromOptions = computed(() =>
  controllable.value.map((p) => ({ id: p.id, name: p.name, detail: `№ ${p.id}` })),
);
const origin = computed(() => g.state.provinces.find((p) => p.id === from.value));
const adjacent = computed(() =>
  g.state.borders
    .filter((b) => [b.a, b.b].includes(from.value))
    .map((b) => {
      const id = b.a === from.value ? b.b : b.a;
      const p = g.state.provinces[id - 1];
      return {
        id,
        name: p.name,
        detail:
          (p.ruin ? `Руины · ${p.ruin.name}` : (p.ownerName ?? "Свободна")) +
          (b.river ? (b.bridge ? " · мост" : " · река") : "") +
          (p.colony ? " · колония" : ""),
        sea: false,
        river: b.river,
        bridge: b.bridge,
      };
    }),
);
const neighbors = computed(() => {
  const list = adjacent.value;
  if (!props.army || !origin.value?.port) return list;
  const routes = g.state.provinces
    .filter((p) => p.port && p.id !== from.value && !list.some((a) => a.id === p.id))
    .map((p) => ({
      id: p.id,
      name: p.name,
      detail: `${p.ownerName ?? ""} · морем`,
      river: false,
      bridge: false,
      sea: true,
    }));
  return [...list, ...routes];
});
const target = computed(() => g.state.provinces[to.value - 1]);
const edge = computed(() => neighbors.value.find((p) => p.id === to.value));
const mine = computed(() => origin.value?.ownerId === own.value);
const general = computed(() => g.state.role === "owner" || g.state.role === "general");
const canMove = computed(
  () =>
    target.value?.ownerId === own.value ||
    g.relations.alliances.some(
      (a) => a.members.includes(own.value ?? 0) && a.members.includes(target.value?.ownerId ?? 0),
    ),
);
const squad = ref(0);
const groups = computed(() => [
  ...(mine.value ? [{ id: 0, name: "Местный гарнизон" }] : []),
  ...g.state.groups
    .filter((f) => f.controller === own.value && f.province === from.value)
    .map((f) => ({ id: f.id, name: `Отряд №${f.id}`, detail: g.name(f.owner) })),
]);
const ready = computed(() => {
  if (!squad.value) return origin.value?.ready;
  const f = g.state.groups.find((f) => f.id === squad.value);
  if (f && f.movedAt !== g.state.tick)
    return { soldiers: f.units[0], tanks: f.units[1], cruisers: f.units[2] };
  return undefined;
});
watch(
  groups,
  (list) => {
    if (!list.some((f) => f.id === squad.value)) squad.value = list[0]?.id ?? 0;
  },
  { immediate: true },
);
watch(
  controllable,
  (list) => {
    if (!list.some((p) => p.id === from.value))
      from.value =
        list.find((p) => p.id === g.current.id)?.id ??
        list.find((p) =>
          g.state.borders.some((b) => [b.a, b.b].includes(p.id) && [b.a, b.b].includes(g.current.id)),
        )?.id ??
        list[0]?.id ??
        0;
  },
  { immediate: true },
);
watch(
  neighbors,
  (list) => {
    if (!list.some((p) => p.id === to.value))
      to.value = list.find((p) => p.id === g.current.id)?.id ?? list[0]?.id ?? 0;
  },
  { immediate: true },
);
const unit = ref<Model["RecruitRequest"]["unit"]>("soldier");
const count = ref(1);
const troops = ref({ soldiers: 1, tanks: 0, cruisers: 0 });
const naval = computed(
  () =>
    !!origin.value?.port &&
    !!target.value?.port &&
    troops.value.cruisers > 0 &&
    !troops.value.soldiers &&
    !troops.value.tanks,
);
watch(
  () => edge.value?.sea,
  (sea) => {
    if (sea) troops.value = { soldiers: 0, tanks: 0, cruisers: 1 };
    else if (naval.value || troops.value.cruisers) troops.value = { soldiers: 1, tanks: 0, cruisers: 0 };
  },
);
const strike = ref<Model["StrikeRequest"]["kind"]>("drone");
const unitList = [
  { id: "soldier", name: "Пехота", detail: "Казарма · 40 золота" },
  { id: "tank", name: "Танк", detail: "Завод · 250 золота и 30 промышленности" },
  { id: "cruiser", name: "Крейсер", detail: "Порт · 400 золота и 50 промышленности" },
] as const;
const strikes = [
  { id: "drone", name: "Дрон · 120 золота, 15 пром." },
  { id: "bomb", name: "Бомба · 250 золота, 35 пром." },
  { id: "strategic", name: "Стратегический · 2 000 золота, 300 пром." },
] as const;
const labels = {
  bank: "Банк",
  farm: "Ферма",
  factory: "Завод",
  house: "Квартал",
  port: "Порт",
  air_defense: "ПВО",
  barracks: "Казарма",
};
const unitNames = { soldiers: "Пехота", tanks: "Танки", cruisers: "Флот" };
</script>
<template>
  <template v-if="g.state.tech?.underground">
    <h2>Сопротивление · {{ g.state.tech.resistance }} из 8</h2>
    <p>Выберите на карте бывшую провинцию с гарнизоном до двух единиц.</p>
    <button
      type="button"
      class="primary"
      :disabled="g.locked || g.state.tech.resistance < 8 || g.state.role !== 'owner'"
      @click="g.send('/resistance', { provinceId: g.current.id }, 'Поднять восстание?')"
    >
      Восстание · {{ g.current.name }}
    </button>
  </template>
  <template v-else-if="origin">
    <div class="field">
      Исходная земля<GameSelect
        searchable
        label="Исходная земля"
        :options="fromOptions"
        v-model="from"
      />
    </div>
    <div v-if="army">
      <template v-if="mine">
        <p>Пехота {{ origin.soldiers }} · Танки {{ origin.tanks }} · Флот {{ origin.cruisers }}</p>
        <div
          v-for="job in g.state.queue.filter((q) => q.province === from)"
          :key="job.unit"
          class="entry"
        >
          {{ kinds[job.unit] }} в очереди · {{ job.quantity }}
        </div>
        <form
          v-if="general"
          @submit.prevent="g.send(`/provinces/${from}/recruit`, { unit, amount: count })"
        >
          <div class="row">
            <GameSelect label="Тип отряда" v-model="unit" :options="unitList" /><input
              type="number"
              aria-label="Количество"
              min="1"
              :max="unit === 'soldier' ? 20 : unit === 'tank' ? 3 : 2"
              v-model.number="count"
              required
            >
          </div>
          <small>{{ unitList.find((u) => u.id === unit)?.detail }}</small>
          <button class="primary" type="submit" :disabled="g.locked">Поставить в очередь</button>
        </form></template
      >
      <GameSelect v-if="groups.length > 1 || !mine" v-model="squad" label="Отряд" :options="groups" />
    </div>
    <template v-if="target && edge">
      <div class="field">
        {{ army && origin.port ? "Куда отправить" : "Соседняя земля"
        }}<GameSelect searchable label="Выберите провинцию" v-model="to" :options="neighbors" />
      </div>
      <div class="entry row">
        {{ edge.detail }}<button type="button" @click="g.locate(to)">На карте</button>
      </div>
      <template v-if="!army">
        <button
          class="primary"
          type="button"
          v-if="edge.river && !edge.bridge"
          :disabled="g.locked || !general"
          @click="g.send('/bridges', { fromId: from, toId: to })"
        >
          Мост · {{ (g.state.tech?.state ?? 0) >= 2 ? 75 : 150 }} золота
        </button>
        <template v-if="target.ruin">
          <p>В город вернутся 12 жителей. Здания и гарнизон придётся создать заново.</p>
          <button
            class="primary"
            type="button"
            :disabled="
              g.locked ||
              !general ||
              !mine ||
              !!origin.radiation ||
              (edge.river && !edge.bridge && g.state.event !== 'winter') ||
              (g.state.country?.gold ?? 0) < 20000
            "
            @click="
              g.send(
                `/ruins/${target.id}/restore`,
                { formerId: target.ruin.formerId },
                `Восстановить город «${target.name}» за 200 золота?`,
              )
            "
          >
            Восстановить за 200 золота
          </button>
        </template>
        <template v-else-if="!target.ownerId && !target.colony">
          <p>
            {{
              g.state.tech?.state
                ? "Нужны пехотинец, 15 еды и до 150 золота."
                : "Сначала изучите колонизацию в ветке «Государство»."
            }}
          </p>
          <button
            class="primary"
            type="button"
            :disabled="g.locked || !general || !g.state.tech?.state || !mine"
            @click="
              g.send(
                '/colonies',
                { fromId: from, toId: to },
                `Основать колонию на земле «${target.name}»?`,
              )
            "
          >
            Основать колонию
          </button>
        </template>
      </template>
      <template v-else-if="general && target.ownerId">
        <p>
          Доступно {{ ready?.soldiers ?? 0 }} пехоты, {{ ready?.tanks ?? 0 }} танков,
          {{ ready?.cruisers ?? 0 }} крейсеров.
        </p>
        <form
          @submit.prevent="
            g.send(
              '/orders',
              {
                action: canMove ? 'move' : naval ? 'naval' : 'assault',
                fromId: from,
                toId: to,
                units: troops,
                groupId: squad,
              },
              canMove
                ? undefined
                : naval
                  ? `Начать морской бой у порта «${target.name}»?`
                  : `Начать штурм провинции «${target.name}»?`,
            )
          "
        >
          <div class="row">
            <label v-for="(label, k) in unitNames" :key="k"
              >{{ label
              }}<input
                type="number"
                min="0"
                required
                :disabled="edge.sea && k !== 'cruisers'"
                :max="ready?.[k] ?? 0"
                v-model.number="troops[k]"
              ></label
            >
          </div>
          <button type="submit" class="primary" :disabled="g.locked || !ready">
            {{ canMove ? "Переместить" : naval ? "Морской бой" : "Штурмовать" }}
          </button>
        </form>
        <template v-if="!canMove && mine && !edge.sea"
          ><h2>Дистанционный удар</h2>
          <GameSelect label="Тип удара" :options="strikes" v-model="strike" /><button
            class="light"
            type="button"
            :disabled="g.locked"
            @click="
              g.send(
                '/strikes',
                { fromId: from, toId: to, kind: strike },
                `Подтвердить удар по земле «${target.name}»?`,
              )
            "
          >
            Нанести удар
          </button></template
        >
      </template>
    </template>
    <template v-if="!army && mine">
      <h2>Управление землёй</h2>
      <button
        class="light"
        v-if="g.state.country?.capitalId !== from && g.state.role === 'owner'"
        type="button"
        :disabled="g.locked || (g.state.tech?.moves ?? 0) >= 2"
        @click="g.send('/country/capital', { provinceId: from }, 'Перенести столицу за 300 золота?')"
      >
        Перенести столицу · 300 золота
      </button>
      <small v-else-if="g.state.country?.capitalId === from">Здесь находится столица</small>
      <div v-for="(b, i) in origin.buildings" :key="i" class="row entry">
        {{ labels[b]
        }}<button
          type="button"
          class="danger"
          :disabled="g.locked || !['owner', 'minister_economy'].includes(g.state.role ?? '')"
          @click="
            g.send(
              `/buildings/${from * 10 + i + 1}/demolish`,
              { confirm: true, building: b },
              'Снести постройку без возврата её стоимости?',
            )
          "
        >
          Снести
        </button>
      </div>
    </template>
  </template>
</template>
