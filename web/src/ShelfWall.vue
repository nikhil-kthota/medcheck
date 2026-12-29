<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import * as api from './api'
import { flyToDesk } from './motion'
import { vitamins } from './pairs'
import { useDispatch, useSelector } from './redux'
import { find, findMore, openMedicine } from './store'

const dispatch = useDispatch()
const search = useSelector((s) => s.search)
const opened = useSelector((s) => s.opened.item?.id)
const stock = ref<api.Item[]>([])
onMounted(async () => (stock.value = await api.shelf()))

const searching = computed(() => !!search.value.query.trim())
const items = computed(() => {
  if (searching.value) return search.value.items
  return search.value.country && search.value.country !== 'India' ? [] : stock.value
})
const number = new Intl.NumberFormat('en-IN')
const heading = computed(() => {
  const s = search.value
  const q = s.query.trim()
  if (!searching.value) return !s.country || s.country === 'India' ? 'Common in India' : `Search for a medicine sold in ${s.country === 'US' ? 'the US' : s.country}`
  if (s.status === 'error') return "The search didn't work"
  if (s.status === 'searching' && !s.items.length) return 'Looking on the shelves…'
  if (!s.items.length) return `We don't have “${q}”`
  if (s.close) return `Nothing called “${q}”. Did you mean one of these?`
  return `${number.format(s.total)} ${s.total === 1 ? 'match' : 'matches'} for “${q}”`
})

// New results start from the top shelf again.
const wall = ref<HTMLElement>()
watch(() => [search.value.query, search.value.country], () => wall.value?.scrollTo({ top: 0 }))

function take(item: api.Item, e: MouseEvent) {
  flyToDesk(e.currentTarget as HTMLElement)
  dispatch(openMedicine(item))
}
// Four carton designs, picked by name so a box always looks the same.
const design = (s: string) => `d${[...s].reduce((n, c) => n + c.charCodeAt(0), 0) % 4}`
// Only tablets and capsules come in a blister strip.
const inStrips = (name: string) => /(^|[^a-z])(tab|cap)|captab/i.test(name)
// Strength is often the only difference between two cartons.
const inside = (it: api.Item) =>
  vitamins((it.contents ?? []).map((c, _, all) => (all.length === 1 && c.strength ? `${c.name} ${c.strength}` : c.name)).join(', ')) + (it.partial ? ' and more' : '')
</script>

<template>
  <section class="wall" aria-labelledby="wall-title">
    <header>
      <h1 v-if="!searching" class="big">What is this medicine?</h1>
      <h2 id="wall-title" role="status">{{ heading }}</h2>
      <p v-if="search.status === 'error'" class="problem">
        {{ search.error }} <button type="button" class="text" @click="dispatch(find({}))">Search again</button>
      </p>
      <p v-else-if="searching && search.status === 'done' && !search.items.length">
        Check the spelling, {{ search.country ? 'search everywhere, ' : '' }}or type the ingredient printed under the name.
      </p>
    </header>
    <div ref="wall" class="shelves" tabindex="-1">
      <TransitionGroup tag="ul" name="shelf">
        <li v-for="(it, n) in items" :key="it.id" :class="{ boxed: it.country && inStrips(it.name), out: it.id === opened }" :style="{ '--n': Math.min(n % 40, 16) }">
          <button
            type="button" class="carton" :class="[design(it.name), { out: it.id === opened, plainly: !it.country, old: it.discontinued }]"
            :aria-pressed="it.id === opened" @click="take(it, $event)"
          >
            <small>{{ it.country || 'Ingredient' }}<template v-if="it.discontinued">, discontinued</template></small>
            <strong>{{ it.name }}</strong>
            <span>{{ it.country ? inside(it) : 'See what it is used for' }}</span>
          </button>
        </li>
      </TransitionGroup>
      <button v-if="searching && search.items.length < search.total" type="button" class="plain more" @click="dispatch(findMore())">
        Show more
      </button>
    </div>
  </section>
</template>
