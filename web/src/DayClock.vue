<script setup lang="ts">
import { Moon, Pause, Sun } from "@lucide/vue";
import { computed, onUnmounted, ref, watch } from "vue";
import type { Model } from "./api";
import GameDialog from "./ui/GameDialog.vue";

const props = defineProps<{ clock: Model["WorldClock"]; tick: number; epoch: number }>();
const emit = defineEmits<{ boundary: [] }>();
const open = ref(false);
const elapsed = ref(performance.now());
const timer = window.setInterval(() => {
  elapsed.value = performance.now();
}, 250);
onUnmounted(() => clearInterval(timer));
const night = computed(() => props.clock.phase === "night");
const target = computed(() => Date.parse(props.clock.opensAt ?? props.clock.nextTickAt));
const seconds = computed(() =>
  Math.max(0, Math.ceil((target.value - props.epoch - elapsed.value) / 1000)),
);
watch(seconds, (value, prev) => {
  if (value === 0 && prev > 0 && ["day", "night"].includes(props.clock.phase)) emit("boundary");
});
const remaining = computed(() => {
  const s = seconds.value;
  return [Math.floor(s / 3600), Math.floor(s / 60) % 60, s % 60]
    .map((n) => String(n).padStart(2, "0"))
    .join(":");
});
const label = computed(() => {
  if (props.clock.phase === "paused") return "Пауза";
  if (props.clock.phase === "processing" || !seconds.value)
    return night.value ? "Открытие…" : "Идёт расчёт";
  return (night.value ? "До утра " : "До расчёта ") + remaining.value;
});
const times = ["12:00", "15:00", "18:00", "21:00", "00:00"];
const next = computed(() =>
  new Date(props.clock.nextTickAt).toLocaleTimeString("ru-RU", {
    timeZone: "Europe/Moscow",
    hour: "2-digit",
    minute: "2-digit",
  }),
);
</script>
<template>
  <button
    type="button"
    class="world-time"
    @click="open = true"
    aria-haspopup="dialog"
    title="Расписание по Москве"
  >
    <Pause v-if="clock.phase === 'paused'" /><Moon v-else-if="night" /><Sun v-else />
    <span>День {{ tick }}<small>{{ label }}</small></span>
  </button>
  <GameDialog v-if="open" title="Игровой день" @close="open = false">
    <div class="schedule">
      <p v-if="clock.phase === 'paused'">
        Администратор остановил игру. До возобновления доступны карта и отчёты.
      </p>
      <p v-else-if="clock.phase === 'processing'">
        Сервер готовит итоги дня. Карта обновится автоматически.
      </p>
      <p v-else-if="night">
        Сейчас ночь. Можно смотреть карту и отчёты. Команды откроются через {{ remaining }}.
      </p>
      <p v-else>Следующий расчёт в <b>{{ next }} МСК</b>. Осталось {{ remaining }}.</p>
      <div class="hours">
        <span
          v-for="time in times"
          :key="time"
          :class="{ soon: time === next && clock.phase !== 'paused' }"
          >{{
            time
          }}</span
        >
      </div>
      <p>В полночь заканчивается последний день. С 00:00 до 09:00 мир открыт для просмотра.</p>
      <p>
        В 09:00 можно снова строить и торговать. Первый расчёт проходит в 12:00. Всё время указано по
        Москве.
      </p>
    </div>
  </GameDialog>
</template>
