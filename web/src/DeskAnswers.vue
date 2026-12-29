<script setup lang="ts">
import { computed } from 'vue'
import type { Answer } from './api'
import LabelPassage from './LabelPassage.vue'
import { useSelector } from './redux'
import { nameMap } from './pairs'
import { selectAsked } from './store'

defineEmits<{ ask: [question: string] }>()
const ask = useSelector((s) => s.ask)
const medicines = useSelector(selectAsked)
const names = computed(() => nameMap(medicines.value))
const say = (n: string) => names.value.get(n) ?? n

const IDEAS = ['Can I drink alcohol?', 'Will it make me sleepy?', 'I have a kidney problem', 'I missed a dose', 'Can I take it on an empty stomach?']
const groups = computed(() => [...Map.groupBy(ask.value.report?.answers ?? [], (a: Answer) => a.medicine)])
const silent = computed(() => {
  const answered = new Set(groups.value.map(([m]) => m))
  const all = ask.value.about.flatMap((m) => m.parts.map((p) => p.knownAs ?? p.name))
  return [...new Set(all)].filter((m) => !answered.has(m)).map(say)
})
</script>

<template>
  <article class="paper answers">
    <template v-if="ask.status === 'idle'">
      <h3>What do you want to know about {{ medicines.length === 1 ? medicines[0]!.name : 'your medicines' }}?</h3>
      <ul class="ideas">
        <li v-for="q in IDEAS" :key="q"><button type="button" @click="$emit('ask', q)">{{ q }}</button></li>
      </ul>
    </template>
    <template v-else>
      <h3>{{ ask.question }}</h3>
      <p v-if="ask.urgent" class="urgent" role="alert">{{ ask.urgent }}</p>
      <div aria-live="polite">
        <div v-if="ask.status === 'asking'" class="searching">
          <p>Looking through the labels. The first question about a medicine can take a minute.</p>
          <i v-for="n in 5" :key="n" :style="{ '--n': n }" />
        </div>
        <p v-else-if="ask.status === 'error'" class="problem">{{ ask.error }}</p>
        <p v-else-if="!groups.length">Nothing in these labels matched. A pharmacist can answer it.</p>
        <p v-else>
          The closest label passages. They may not answer it fully.
          <template v-if="silent.length"> Nothing matched for {{ silent.join(', ') }}.</template>
        </p>
      </div>
      <section v-for="[m, answers] in groups" :key="m">
        <h4>{{ say(m) }}</h4>
        <LabelPassage v-for="(a, n) in answers" :key="n" :source="a" :of="say(m)" :marks="[{ text: a.text, marked: false }]" />
      </section>
    </template>
  </article>
</template>
