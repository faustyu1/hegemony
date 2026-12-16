<script setup lang="ts">
import type { Model } from "./api";

defineProps<{ color: string; pattern: Model["Flag"] }>();
</script>
<template>
  <svg viewBox="0 0 42 28" class="flag" aria-hidden="true">
    <rect width="42" height="28" :fill="color" />
    <path v-if="pattern === 'stripe'" fill="#fff6d8" d="M0 10h42v8H0z" />
    <path v-if="pattern === 'diagonal'" fill="#fff6d8" d="M0 23L35 0h7v5L7 28H0z" />
    <path v-if="pattern === 'cross'" fill="#fff6d8" d="M10 0h6v11h26v6H16v11h-6V17H0v-6h10z" />
    <path v-if="pattern === 'diamond'" fill="#fff6d8" d="M21 3L35 14 21 25 7 14z" />
  </svg>
</template>
