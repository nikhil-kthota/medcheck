<script setup lang="ts">
import { computed } from 'vue'
import { isWarning } from './pairs'
import { useSelector } from './redux'
import { selectPairs } from './store'

// The lit cross outside every pharmacy. It ripples slowly, lights up for each
// medicine opened, and races while labels are being read.
const pairs = useSelector(selectPairs)
const busy = useSelector((s) => s.check.status === 'checking' || s.ask.status === 'asking' || s.search.status === 'searching' || s.opened.status === 'opening')
const opened = useSelector((s) => s.opened.item?.id)
const found = computed(() => pairs.value.filter((p) => isWarning(p.state)).length)

const N = 9
const dots = Array.from({ length: N * N }, (_, i) => ({ x: i % N, y: Math.floor(i / N) }))
  .filter(({ x, y }) => (x > 2 && x < 6) || (y > 2 && y < 6))
  .map((d) => ({ ...d, far: Math.max(Math.abs(d.x - 4), Math.abs(d.y - 4)) }))
</script>

<template>
  <svg class="cross" :class="{ busy }" viewBox="-1 -1 11 11" aria-hidden="true">
    <g :key="`${found} ${opened}`">
      <circle v-for="d in dots" :key="`${d.x}-${d.y}`" :cx="d.x + 0.5" :cy="d.y + 0.5" r="0.36" :style="{ '--far': d.far, '--diag': d.x + d.y }" />
    </g>
  </svg>
</template>
