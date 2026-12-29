<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Finding } from './api'
import LabelPassage from './LabelPassage.vue'
import { calm } from './motion'
import { isWarning, marksFor, type Pair } from './pairs'
import { useSelector } from './redux'
import { selectNames } from './store'

const props = defineProps<{ pair: Pair }>()
const names = useSelector(selectNames)
const say = (n: string) => names.value.get(n) ?? n
const list = (xs: string[]) => xs.map(say).join(' and ')

const warnings = computed(() => props.pair.findings.filter((f) => isWarning(f.status)))
const others = computed(() => props.pair.findings.filter((f) => !isWarning(f.status)))

const cut = computed(() => {
  const ids = new Set(props.pair.findings.flatMap((f) => f.partialLists ?? []))
  return [ids.has(props.pair.ids[0]) && props.pair.a, ids.has(props.pair.ids[1]) && props.pair.b].filter(Boolean)
})

const headline = computed(() => {
  switch (props.pair.state) {
    case 'waiting': return 'Reading the labels…'
    case 'failed': return 'This pair was not checked.'
    case 'same_ingredient': return 'Both contain the same medicine.'
    case 'mentioned': return 'The labels talk about this pair.'
    case 'incomplete': return "We couldn't check this pair fully."
    case 'no_labels': return 'We have no official label for either one.'
    default: return 'The labels we searched don’t mention this pair.'
  }
})

function explain(f: Finding): string {
  const gaps = [...new Set([...(f.missingLabels ?? []), ...(f.unknownGroups ?? [])])]
  if (f.status === 'no_labels') return 'No official label to search, so we know nothing about this pair.'
  if (f.status === 'incomplete' && !gaps.length) return 'No mention found in either label.'
  if (f.status === 'incomplete') return `Nothing found, but our information on ${list(gaps)} is incomplete.`
  return 'No mention found in either label.'
}

// Passages behind a plain-language line come first; the rest wait behind a button.
const all = ref(false)
function passages(f: Finding) {
  const cited = new Set(f.points.map((p) => p.evidence))
  const order = f.evidence.map((ev, i) => ({ ev, i })).sort((a, b) => +cited.has(b.i) - +cited.has(a.i))
  const first = Math.max(cited.size, 1)
  return { shown: all.value ? order : order.slice(0, first), more: order.length - first }
}

const lit = ref('')
const idOf = (f: Finding, i: number) => `p-${f.ingredientA}-${f.ingredientB}-${i}`.replace(/\W+/g, '-')
function show(f: Finding, i: number) {
  lit.value = idOf(f, i)
  const el = document.getElementById(lit.value)
  el?.scrollIntoView({ behavior: calm() ? 'auto' : 'smooth', block: 'nearest' })
  el?.focus({ preventScroll: true })
}
</script>

<template>
  <article class="paper leaflet">
    <header>
      <h3>{{ pair.a }} <span>+</span> {{ pair.b }}</h3>
      <p class="verdict">{{ headline }}</p>
      <p v-if="pair.state === 'no_mention'">That is not proof they are fine together. Ask a pharmacist if you're unsure.</p>
      <p v-else-if="pair.state === 'mentioned'">Show this to your doctor or pharmacist. They know your doses and history.</p>
      <p v-else-if="!isWarning(pair.state) && pair.state !== 'waiting'">Ask a pharmacist about this one.</p>
    </header>

    <p v-if="cut.length" class="note">
      {{ cut.join(' and ') }} {{ cut.length > 1 ? 'contain' : 'contains' }} more than our list shows, and we couldn't check the rest.
    </p>

    <section v-for="f in warnings" :key="f.ingredientA + f.ingredientB" class="finding" :class="{ solo: !f.evidence.length }">
      <div class="says">
        <h4>{{ f.status === 'same_ingredient' ? say(f.ingredientA) : `${say(f.ingredientA)} and ${say(f.ingredientB)}` }}</h4>
        <p v-if="f.status === 'same_ingredient'">
          {{ pair.a }} and {{ pair.b }} both contain {{ say(f.ingredientA) }}, so taking both adds up to more of it than either
          strip shows. Ask a pharmacist about the total.
        </p>
        <ul v-else-if="f.points.length">
          <li v-for="p in f.points" :key="p.effect">
            <button type="button" @click="show(f, p.evidence)">{{ p.text }}</button>
          </li>
        </ul>
        <p v-else>We couldn't put this one in plain words. Read the label text.</p>
      </div>
      <div v-if="f.evidence.length">
        <div class="passages">
        <LabelPassage
          v-for="{ ev, i } in passages(f).shown" :id="idOf(f, i)" :key="i" :source="ev" :of="say(ev.labelOf)"
          :marks="marksFor(f, ev)" :no-issue="ev.saysNoIssue" :class="{ lit: lit === idOf(f, i) }"
        />
        </div>
        <button v-if="passages(f).more > 0" type="button" class="text" @click="all = !all">
          {{ all ? 'Show fewer passages' : `Show ${passages(f).more} more from the labels` }}
        </button>
      </div>
    </section>

    <section v-if="others.length && (warnings.length || others.length > 1 || pair.state === 'incomplete')" class="others">
      <h4>{{ warnings.length ? 'The rest of what they contain' : 'What we looked at' }}</h4>
      <ul>
        <li v-for="f in others" :key="f.ingredientA + f.ingredientB">
          <b>{{ say(f.ingredientA) }} and {{ say(f.ingredientB) }}</b> {{ explain(f) }}
        </li>
      </ul>
    </section>
  </article>
</template>
