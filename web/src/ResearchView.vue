<script setup lang="ts">
import { Check, Hourglass, Lock } from "@lucide/vue";
import { amount } from "./api";
import { useSession } from "./campaign";

const g = useSession();
const branches = [
  {
    id: "economy",
    name: "Экономика",
    role: "minister_economy",
    items: [
      ["Аграрная реформа", "Фермы дают на 15% больше еды"],
      ["Банковское дело", "Банки +5, стройка дешевле на 15%"],
      ["Индустриализация", "Заводы +20%, дроны и доступ к танкам при военной II"],
      ["Урбанизация", "Пятый слот в каждой провинции"],
    ],
  },
  {
    id: "military",
    name: "Военная доктрина",
    role: "general",
    items: [
      ["Модернизация", "Пехота сильнее на 15%"],
      ["Бронетанковый корпус", "Танки +10%, требуется экономика III для найма"],
      ["Воздушный щит", "ПВО и снижение урона от бомб на 20%"],
      ["Стратегическое вооружение", "Открывает два новых типа ударов"],
    ],
  },
  {
    id: "state",
    name: "Государство",
    role: "owner",
    items: [
      ["Колонизация", "Новые земли, лимит +2"],
      ["Инженерия и медицина", "Мосты за полцены, до 5 колоний, иммунитет"],
      ["Разведка", "Точный гарнизон соседей, лимит +3"],
      ["Подпольная сеть", "Сопротивление при потере последней земли"],
    ],
  },
] as const;
const prices = [40000, 55000, 70000, 90000];
</script>
<template>
  <template v-if="g.state.tech && g.state.country">
    <p>Одно исследование занимает два дня. В каждой ветке уровни открываются по порядку.</p>
    <template v-for="b in branches" :key="b.id">
      <h2 class="row">{{ b.name }}<small>{{ g.state.tech[b.id] }} из 4</small></h2>
      <button
        class="building"
        type="button"
        v-for="([ name, text ], i) in b.items"
        :key="name"
        :disabled="
          g.locked ||
          g.state.tech.underground ||
          !!g.state.tech.research ||
          i !== g.state.tech[b.id] ||
          !['owner', b.role].includes(g.state.role ?? '') ||
          prices[i] > g.state.country.gold
        "
        @click="
          g.send(
            '/country/focus',
            { branch: b.id, level: i + 1 },
            `Начать исследование «${name}» за ${amount(prices[i])} золота?`,
          )
        "
      >
        <Check v-if="g.state.tech[b.id] > i" /><Hourglass
          v-else-if="g.state.tech.research?.branch === b.id && g.state.tech.research.level === i + 1"
        /><Lock v-else-if="g.state.tech[b.id] < i" />
        <span>{{ name }}<small>{{ text }}</small></span>
        <b v-if="g.state.tech.research?.branch === b.id && g.state.tech.research.level === i + 1"
          >День {{ g.state.tech.research.due }}</b
        ><b v-else-if="g.state.tech[b.id] <= i">{{ amount(prices[i]) }}</b>
      </button>
    </template>
  </template>
</template>
