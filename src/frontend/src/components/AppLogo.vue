<script setup lang="ts">
withDefaults(
  defineProps<{
    size?: number
  }>(),
  {
    size: 36,
  },
)
</script>

<template>
  <svg
    :width="size"
    :height="size"
    viewBox="0 0 40 40"
    fill="none"
    xmlns="http://www.w3.org/2000/svg"
    class="shrink-0"
    aria-hidden="true"
  >
    <defs>
      <linearGradient id="ytbDlLogoGrad" x1="0" y1="0" x2="40" y2="40" gradientUnits="userSpaceOnUse">
        <stop offset="0%" stop-color="#2196f3" />
        <stop offset="100%" stop-color="#7c4dff" />
      </linearGradient>
    </defs>
    <rect width="40" height="40" rx="11" fill="url(#ytbDlLogoGrad)" />
    <path
      d="M15 12.5L26.5 19.5L15 26.5V12.5Z"
      fill="white"
      fill-opacity="0.96"
    />
    <path
      d="M27.5 22.5V29.5M27.5 29.5L24.2 26.4M27.5 29.5L30.8 26.4"
      stroke="white"
      stroke-width="2.4"
      stroke-linecap="round"
      stroke-linejoin="round"
    />
  </svg>
</template>
