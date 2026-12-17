<script setup lang="ts">
import { Check, Coins, Hourglass, Landmark, Link2, Lock, Sparkles, Swords } from "@lucide/vue";
import { computed, ref, watchEffect } from "vue";
import { amount } from "./api";
import { roles, useSession } from "./campaign";

const g = useSession();

type BranchId = "economy" | "military" | "state";

interface TechItem {
  name: string;
  short: string;
  text: string;
  tankLink?: boolean;
}

const branches: {
  id: BranchId;
  name: string;
  shortName: string;
  role: "minister_economy" | "general" | "owner";
  icon: typeof Coins;
  items: TechItem[];
}[] = [
  {
    id: "economy",
    name: "Экономика",
    shortName: "Эконом.",
    role: "minister_economy",
    icon: Coins,
    items: [
      {
        name: "Аграрная реформа",
        short: "Аграр.",
        text: "Фермы производят на 15% больше еды.",
      },
      {
        name: "Банковское дело",
        short: "Банки",
        text: "+5 золота с каждого банка, стройка дешевле на 15% (кроме жилых кварталов).",
      },
      {
        name: "Индустриализация",
        short: "Индустр.",
        text: "Заводы +20%, открывает дроны и является 2-м условием для найма танков.",
        tankLink: true,
      },
      {
        name: "Урбанизация",
        short: "Урбан.",
        text: "Открывает 5-й слот застройки в каждой провинции.",
      },
    ],
  },
  {
    id: "military",
    name: "Военная доктрина",
    shortName: "Военная",
    role: "general",
    icon: Swords,
    items: [
      {
        name: "Модернизация",
        short: "Модерн.",
        text: "Боевая сила пехоты увеличивается на 15%.",
      },
      {
        name: "Бронетанковый корпус",
        short: "Танки",
        text: "Танки +10% к силе и 1-е условие найма (также нужна Индустриализация).",
        tankLink: true,
      },
      {
        name: "Воздушный щит",
        short: "ПВО",
        text: "Открывает постройку ПВО и снижает урон от бомб на 20%.",
      },
      {
        name: "Стратегическое вооружение",
        short: "Стратег.",
        text: "Открывает авиабомбы и стратегический удар.",
      },
    ],
  },
  {
    id: "state",
    name: "Государство",
    shortName: "Госуд.",
    role: "owner",
    icon: Landmark,
    items: [
      {
        name: "Колонизация",
        short: "Колонии",
        text: "Открывает колонизацию (до 3 сразу) и +2 к лимиту провинций.",
      },
      {
        name: "Инженерия и медицина",
        short: "Инженер.",
        text: "Мосты за полцены (75 зол.), до 5 колоний, иммунитет к эпидемиям, лимит +2.",
      },
      {
        name: "Разведка",
        short: "Разведка",
        text: "Показывает точный размер гарнизонов соседей и даёт +3 к лимиту провинций.",
      },
      {
        name: "Подпольная сеть",
        short: "Подполье",
        text: "При потере всех земель страна уходит в подполье и может поднять восстание.",
      },
    ],
  },
];

const romans = ["I", "II", "III", "IV"] as const;
const prices = [40000, 55000, 70000, 90000] as const;

type NodeStatus = "done" | "active" | "available" | "locked";

function statusOf(branch: BranchId, idx: number): NodeStatus {
  const tech = g.state.tech;
  if (!tech) return "locked";
  if (tech[branch] > idx) return "done";
  if (tech.research?.branch === branch && tech.research.level === idx + 1) return "active";
  if (tech[branch] === idx) return "available";
  return "locked";
}

function canAffordAndAct(branch: BranchId, idx: number): boolean {
  const tech = g.state.tech;
  const country = g.state.country;
  if (!tech || !country) return false;
  const b = branches.find((x) => x.id === branch);
  if (!b) return false;
  return (
    !g.locked &&
    !tech.underground &&
    !tech.research &&
    idx === tech[branch] &&
    ["owner", b.role].includes(g.state.role ?? "") &&
    prices[idx] <= country.gold
  );
}

const picked = ref<{ branch: BranchId; idx: number }>({ branch: "state", idx: 0 });
let initialized = false;

watchEffect(() => {
  const tech = g.state.tech;
  if (!tech || initialized) return;
  initialized = true;
  if (tech.research) {
    picked.value = { branch: tech.research.branch as BranchId, idx: tech.research.level - 1 };
    return;
  }
  for (const b of branches) {
    const lvl = tech[b.id];
    if (lvl < 4) {
      picked.value = { branch: b.id, idx: lvl };
      return;
    }
  }
  picked.value = { branch: "economy", idx: 3 };
});

const selectedBranch = computed(() => branches.find((b) => b.id === picked.value.branch) ?? branches[0]);
const selectedItem = computed(() => selectedBranch.value.items[picked.value.idx]);
const selectedStatus = computed(() => statusOf(picked.value.branch, picked.value.idx));
const selectedPrice = computed(() => prices[picked.value.idx]);
const selectedReady = computed(() => canAffordAndAct(picked.value.branch, picked.value.idx));

const blockedReason = computed(() => {
  const tech = g.state.tech;
  const country = g.state.country;
  if (!tech || !country) return "";
  const st = selectedStatus.value;
  if (st === "done") return "Веха уже изучена.";
  if (st === "active") return `Исследуется · завершится на день ${tech.research?.due}.`;
  if (st === "locked") {
    const prev = selectedBranch.value.items[picked.value.idx - 1];
    return prev ? `Сначала изучите «${prev.name}».` : "Недоступно.";
  }
  if (tech.underground) return "Недоступно в подполье.";
  if (g.locked) return "Исследования закрыты во время паузы или ночи.";
  if (tech.research) return `Сейчас идёт другое исследование (до дня ${tech.research.due}).`;
  if (!["owner", selectedBranch.value.role].includes(g.state.role ?? "")) {
    return `Нужна роль: Правитель или ${roles[selectedBranch.value.role]}.`;
  }
  if (selectedPrice.value > country.gold) {
    return `Не хватает ${amount(selectedPrice.value - country.gold)} золота.`;
  }
  return "";
});

function startResearch() {
  const item = selectedItem.value;
  const b = selectedBranch.value;
  const i = picked.value.idx;
  g.send(
    "/country/focus",
    { branch: b.id, level: i + 1 },
    `Начать исследование «${item.name}» за ${amount(prices[i])} золота?`,
  );
}
</script>
<template>
  <div v-if="g.state.tech && g.state.country" class="tech-tree-wrap">
    <p class="hint">
      Одно исследование занимает <b>2 дня</b>. Выберите любую веху в ветках ниже, чтобы увидеть эффект и
      требования.
    </p>

    <div class="tree-grid">
      <div v-for="b in branches" :key="b.id" class="branch-col">
        <div class="branch-head">
          <component :is="b.icon" :size="15" />
          <span>{{ b.shortName }}</span>
          <small>{{ g.state.tech[b.id] }}/4</small>
        </div>

        <div class="branch-track">
          <template v-for="(item, i) in b.items" :key="item.name">
            <div
              v-if="i > 0"
              class="stem"
              :class="{
                lit: g.state.tech[b.id] >= i,
                active: g.state.tech.research?.branch === b.id && g.state.tech.research.level === i + 1,
              }"
            />
            <button
              type="button"
              class="milestone"
              :class="[
                statusOf(b.id, i),
                {
                  selected: picked.branch === b.id && picked.idx === i,
                  affordable: canAffordAndAct(b.id, i),
                },
              ]"
              :aria-pressed="picked.branch === b.id && picked.idx === i"
              @click="picked = { branch: b.id, idx: i }"
            >
              <span class="m-top">
                <b class="m-roman">{{ romans[i] }}</b>
                <Check v-if="statusOf(b.id, i) === 'done'" :size="13" />
                <Hourglass v-else-if="statusOf(b.id, i) === 'active'" :size="13" />
                <Sparkles v-else-if="canAffordAndAct(b.id, i)" :size="13" />
                <Lock v-else-if="statusOf(b.id, i) === 'locked'" :size="12" />
              </span>
              <span class="m-title">{{ item.short }}</span>
              <span class="m-meta">
                <template v-if="statusOf(b.id, i) === 'done'">Готово</template>
                <template v-else-if="statusOf(b.id, i) === 'active'"
                  >Д. {{ g.state.tech.research?.due }}</template
                >
                <template v-else>{{ amount(prices[i]) }}</template>
              </span>
              <span v-if="item.tankLink" class="m-link" title="Связано с открытием танков">
                <Link2 :size="10" />
              </span>
            </button>
          </template>
        </div>
      </div>
    </div>

    <div class="tank-note">
      <Link2 :size="13" />
      <span>Для найма танков нужны обе вехи со значком связи (Эконом. III + Военная II).</span>
    </div>

    <article class="detail-card" :class="selectedStatus">
      <div class="detail-head">
        <span class="detail-eyebrow">{{ selectedBranch.name }} · Уровень {{ romans[picked.idx] }}</span>
        <span class="detail-badge" :class="selectedStatus">
          {{
            selectedStatus === "done"
              ? "Изучено"
              : selectedStatus === "active"
                ? `День ${g.state.tech.research?.due}`
                : selectedReady
                  ? "Доступно"
                  : selectedStatus === "available"
                    ? `${amount(selectedPrice)} зол.`
                    : "Закрыто"
          }}
        </span>
      </div>
      <h3>{{ selectedItem.name }}</h3>
      <p class="detail-text">{{ selectedItem.text }}</p>
      <button v-if="selectedReady" type="button" class="primary detail-btn" @click="startResearch">
        Исследовать за {{ amount(selectedPrice) }} золота
      </button>
      <p v-else class="detail-reason">{{ blockedReason }}</p>
    </article>
  </div>
</template>
<style scoped>
.tech-tree-wrap {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.tree-grid {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 8px;
}
.branch-col {
  display: flex;
  flex-direction: column;
  align-items: center;
  min-width: 0;
}
.branch-head {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  margin-bottom: 8px;
  text-align: center;
  color: var(--ink);
  font-size: 12px;
  font-weight: 600;
}
.branch-head small {
  font-size: 11px;
  font-weight: 500;
  color: var(--muted);
}
.branch-track {
  display: flex;
  flex-direction: column;
  align-items: center;
  width: 100%;
}
.stem {
  width: 2.5px;
  height: 12px;
  background: #163c4124;
  border-radius: 2px;
}
.stem.lit {
  background: var(--ink);
}
.stem.active {
  background: #c98a1c;
}
.milestone {
  position: relative;
  width: 100%;
  min-height: 62px;
  padding: 6px 5px;
  border-radius: 10px;
  border: 1.5px solid #163c4124;
  background: #fffdf6;
  color: var(--ink);
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  text-align: center;
  transition:
    transform 0.12s,
    border-color 0.12s,
    background 0.12s,
    box-shadow 0.12s;
}
.milestone:hover {
  transform: translateY(-1px);
  border-color: #10344366;
}
.milestone.done {
  background: var(--ink);
  border-color: var(--ink);
  color: var(--paper);
}
.milestone.done .m-roman,
.milestone.done svg {
  color: var(--gold);
}
.milestone.done .m-meta {
  color: #cde6de;
}
.milestone.active {
  background: #fdf2d0;
  border-color: #c98a1c;
  color: #5a3a06;
}
.milestone.available {
  background: #eef7f4;
  border-color: #2f7d7688;
}
.milestone.affordable {
  background: #e2f5ee;
  border-color: #1e7a64;
  box-shadow: 0 0 0 2px #1e7a6424;
}
.milestone.locked {
  background: #f3f0e4;
  color: #5a6c70;
  opacity: 0.78;
}
.milestone.selected {
  outline: 2.5px solid #d68a25;
  outline-offset: 1px;
  opacity: 1;
}
.m-top {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  font-size: 11px;
}
.m-roman {
  font-family: var(--serif);
  font-size: 12px;
  font-weight: 700;
}
.m-title {
  font-size: 11.5px;
  font-weight: 600;
  line-height: 1.15;
  max-width: 100%;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.m-meta {
  font-size: 10.5px;
  color: var(--muted);
}
.m-link {
  position: absolute;
  top: 4px;
  right: 4px;
  color: #b77b1a;
  display: grid;
  place-items: center;
}
.milestone.done .m-link {
  color: var(--gold);
}
.tank-note {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  font-size: 11.5px;
  color: var(--muted);
  line-height: 1.35;
}
.tank-note svg {
  flex-shrink: 0;
  margin-top: 2px;
  color: #b77b1a;
}
.detail-card {
  padding: 14px;
  border-radius: 12px;
  background: #fffdf6;
  border: 1px solid #163c4128;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.detail-card.done {
  border-color: var(--ink);
  background: #f2f7f5;
}
.detail-card.active {
  border-color: #c98a1c;
  background: #fef8e4;
}
.detail-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.detail-eyebrow {
  font-size: 11.5px;
  font-weight: 600;
  color: var(--muted);
  text-transform: uppercase;
  letter-spacing: 0.04em;
}
.detail-badge {
  font-size: 11px;
  font-weight: 600;
  padding: 2px 8px;
  border-radius: 999px;
  background: #163c4114;
  color: var(--ink);
}
.detail-badge.done {
  background: var(--ink);
  color: var(--gold);
}
.detail-badge.active {
  background: #f4c96866;
  color: #5a3a06;
}
.detail-card h3 {
  margin: 0;
  font: 600 17px / 1.25 var(--serif);
  color: var(--ink);
}
.detail-text {
  margin: 0;
  font-size: 13.5px;
  line-height: 1.45;
  color: #1c474f;
}
.detail-btn {
  margin-top: 6px;
  width: 100%;
}
.detail-reason {
  margin: 4px 0 0;
  font-size: 12.5px;
  color: var(--muted);
  font-weight: 500;
}
</style>
