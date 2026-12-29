<script setup lang="ts">
// One segment per ingredient, so a combination tablet looks like one.
defineProps<{ parts: number }>()
</script>

<template>
  <span class="pill"><i v-for="n in Math.min(Math.max(parts, 1), 6)" :key="n" /></span>
</template>
