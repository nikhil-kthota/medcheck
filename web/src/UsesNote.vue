<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Uses } from './api'

const props = defineProps<{ uses: Uses }>()
const LONG = 330
const all = ref(false)
const long = computed(() => props.uses.text.length > LONG + 60)
const text = computed(() => (all.value || !long.value ? props.uses.text : `${props.uses.text.slice(0, LONG).replace(/\s+\S*$/, '')}…`))
</script>

<template>
  <div class="uses">
    <p><mark>{{ text }}</mark> <button v-if="long" type="button" class="text" @click="all = !all">{{ all ? 'Show less' : 'Show all' }}</button></p>
    <p v-if="uses.works">{{ uses.works }}</p>
    <p class="fine">
      {{ uses.isSummary ? 'Our short summary of' : 'From' }}
      <a :href="uses.url" target="_blank" rel="noopener noreferrer">{{ uses.source }}{{ uses.title ? `: ${uses.title}` : '' }}</a>
    </p>
  </div>
</template>
