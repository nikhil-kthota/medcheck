<script setup lang="ts">
import { computed } from 'vue'
import type { Source } from './api'
import { labelDate, type Mark } from './pairs'

const props = defineProps<{ source: Source; of: string; marks: Mark[]; noIssue?: boolean }>()
const from = computed(() =>
  [props.source.country && `${props.source.country} label`, props.source.section, labelDate(props.source.labelDate)]
    .filter(Boolean)
    .join(', '),
)
</script>

<template>
  <figure class="passage" tabindex="-1">
    <figcaption>
      <b>{{ of }}</b> {{ from }}
    </figcaption>
    <blockquote>
      <template v-for="(m, n) in marks" :key="n"><mark v-if="m.marked">{{ m.text }}</mark><template v-else>{{ m.text }}</template></template>
    </blockquote>
    <p v-if="source.isSummary" class="fine">Our short summary of that label, not its exact words.</p>
    <p v-if="noIssue" class="fine">This passage may be saying there is no important effect. Read it in full.</p>
    <a :href="source.url" target="_blank" rel="noopener noreferrer" :aria-label="`Open the full ${of} label`">Open the full label</a>
  </figure>
</template>
