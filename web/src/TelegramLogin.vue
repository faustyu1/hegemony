<script setup lang="ts">
import { Crown, Send } from "@lucide/vue";

defineProps<{ browser: boolean }>();
const params = new URLSearchParams(location.search);
const invite = params.get("join");
const link = invite
  ? `/api/v1/auth/telegram?join=${encodeURIComponent(invite)}`
  : "/api/v1/auth/telegram";
</script>
<template>
  <div class="landfall">
    <section>
      <div class="seal"><Crown :size="36" :stroke-width="1.5" /></div>
      <h1>Гегемония</h1>
      <p v-if="!browser">Откройте игру заново из Telegram.</p>
      <template v-else>
        <p v-if="params.has('login')" role="alert">Вход не завершён. Попробуйте ещё раз.</p>
        <p v-else>
          {{
            invite
              ? "Войдите, чтобы принять приглашение в страну."
              : "Войдите, чтобы основать страну или вернуться в свой город."
          }}
        </p>
        <a :href="link"><Send :size="19" />Войти через Telegram</a>
      </template>
    </section>
  </div>
</template>
<style scoped>
.landfall {
  min-height: 100dvh;
  display: grid;
  align-items: center;
  padding: clamp(20px, 8vw, 150px);
  background:
    linear-gradient(90deg, #0d303cee 5%, #0d303cad 40%, #0d303c16 86%),
    url("/api/v1/map.png") 28% center / cover,
    #113946;
  color: var(--paper);
}
.landfall section {
  max-width: 415px;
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
p:not([role]) {
  color: var(--paper);
}
p {
  font-size: clamp(16px, 1.7vw, 20px);
  line-height: 1.55;
  text-wrap: balance;
  margin: 22px 0 34px;
}
p[role="alert"] {
  text-shadow: none;
}
a {
  display: inline-flex;
  align-items: center;
  gap: 12px;
  padding: 17px 24px;
  color: var(--ink);
  font-weight: 650;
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
@media (max-width: 680px) {
  .landfall {
    align-items: end;
    padding-bottom: max(11dvh, env(safe-area-inset-bottom));
    background-image:
      linear-gradient(0deg, #0b2f3c 3%, #0b2f3cd4 40%, #0b2f3c1a 80%), url("/api/v1/map.png");
    background-position: 55% 40%;
  }
  a {
    width: 100%;
    justify-content: center;
  }
}
</style>
