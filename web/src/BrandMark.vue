<script setup lang="ts">
withDefaults(defineProps<{ size?: number; framed?: boolean }>(), {
  size: 26,
  framed: false,
});
</script>
<template>
  <svg
    :width="size"
    :height="size"
    viewBox="0 0 64 64"
    fill="none"
    class="brand-mark"
    aria-hidden="true"
  >
    <rect v-if="framed" width="64" height="64" rx="14" fill="#0b242f" />
    <path
      d="M20.5 18.8A18.5 18.5 0 0 0 13.5 34a18.5 18.5 0 0 0 13.2 17.7M37.3 51.7A18.5 18.5 0 0 0 50.5 34a18.5 18.5 0 0 0-7-15.2"
      stroke="currentColor"
      stroke-width="2.5"
      stroke-linecap="round"
      opacity="0.92"
    />
    <path
      d="M24.2 15.2l-2.6-6.3 5.7 3.7L32 5.4l4.7 7.2 5.7-3.7-2.6 6.3-4.6-2.4L32 10.6l-3.2 2.2-4.6 2.4z"
      fill="currentColor"
    />
    <polygon points="32,34 42.5,23.5 35.5,34" fill="currentColor" />
    <polygon points="32,34 42.5,23.5 32,30.5" fill="#f6f2e7" />
    <polygon points="32,34 42.5,44.5 32,37.5" fill="currentColor" />
    <polygon points="32,34 42.5,44.5 35.5,34" fill="#f6f2e7" />
    <polygon points="32,34 21.5,44.5 28.5,34" fill="currentColor" />
    <polygon points="32,34 21.5,44.5 32,37.5" fill="#f6f2e7" />
    <polygon points="32,34 21.5,23.5 32,30.5" fill="currentColor" />
    <polygon points="32,34 21.5,23.5 28.5,34" fill="#f6f2e7" />
    <polygon points="32,12 36,34 32,34" fill="currentColor" />
    <polygon points="32,12 28,34 32,34" fill="#f6f2e7" />
    <polygon points="54,34 32,38 32,34" fill="currentColor" />
    <polygon points="54,34 32,30 32,34" fill="#f6f2e7" />
    <polygon points="32,56 28,34 32,34" fill="currentColor" />
    <polygon points="32,56 36,34 32,34" fill="#f6f2e7" />
    <polygon points="10,34 32,30 32,34" fill="currentColor" />
    <polygon points="10,34 32,38 32,34" fill="#f6f2e7" />
    <polygon points="32,27.5 38.5,34 32,40.5 25.5,34" fill="#0b242f" />
    <polygon points="32,30 36,34 32,38 28,34" fill="#f6f2e7" />
  </svg>
</template>
<style scoped>
.brand-mark {
  display: block;
  flex-shrink: 0;
  color: var(--gold);
}
</style>
