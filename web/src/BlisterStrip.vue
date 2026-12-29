<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { pillIn, pillOut } from './motion'
import { isWarning, STATE_LABEL, type Pair, type PairState } from './pairs'
import PillCapsule from './PillCapsule.vue'
import { useDispatch, useSelector } from './redux'
import { checkPairs, removeFromStrip, selectOpenPair, selectPair, selectPairs, setMode } from './store'

const dispatch = useDispatch()
const medicines = useSelector((s) => s.strip)
const check = useSelector((s) => s.check)
const pairs = useSelector(selectPairs)
const open = useSelector(selectOpenPair)

// The strip runs across when every pocket fits, and down when it doesn't.
const MIN_POCKET = 58
const TOP = 26 // room for the highest knot
const root = ref<HTMLElement>()
const air = ref<HTMLElement>()
const width = ref(900)
const height = ref(260)
const room = ref(400)
let watcher: ResizeObserver | undefined
onMounted(() => {
  watcher = new ResizeObserver(() => {
    width.value = root.value!.clientWidth
    room.value = root.value!.clientHeight - 26 // less its padding
    height.value = air.value?.clientHeight ?? 260
  })
  watcher.observe(root.value!)
  watcher.observe(air.value!)
})
onBeforeUnmount(() => watcher?.disconnect())

const count = computed(() => medicines.value.length)
const across = computed(() => width.value >= 500 && width.value / Math.max(count.value, 4) >= MIN_POCKET)
const empties = computed(() => (across.value ? Math.max(4 - count.value, 0) : 0))
// Running down, rows shrink to stay on the screen. Past the minimum the strip scrolls.
const row = computed(() => Math.max(56, Math.min(84, room.value / Math.max(count.value, 1))))
const fits = computed(() => row.value * count.value <= room.value + 1)
const pocket = computed(() => (across.value ? width.value / (count.value + empties.value) : row.value))
const down = computed(() => Math.min(210, width.value * 0.56)) // strip width when it runs down

const step = computed(() => {
  const levels = Math.max(count.value - 1, 1)
  return across.value ? Math.min(110, (height.value - TOP) / levels) : Math.min(64, (width.value - down.value - 30) / levels)
})

interface Link { pair: Pair; path: string; x: number; y: number; order: number }
const links = computed<Link[]>(() =>
  pairs.value.map((pair) => {
    const from = pocket.value * (pair.i + 0.5)
    const to = pocket.value * (pair.j + 0.5)
    const peak = step.value * (pair.j - pair.i)
    const pull = (peak * 4) / 3 // a cubic peaks at 3/4 of its handles
    const order = pair.j - pair.i
    if (across.value) {
      const base = height.value
      return {
        pair, order,
        path: `M${from} ${base}C${from} ${base - pull} ${to} ${base - pull} ${to} ${base}`,
        x: (from + to) / 2,
        y: base - peak,
      }
    }
    return { pair, order, path: `M0 ${from}C${pull} ${from} ${pull} ${to} 0 ${to}`, x: peak, y: (from + to) / 2 }
  }),
)
// The open link is drawn last so it sits on top.
const rank = (p: Pair) => (p.key === open.value?.key ? 2 : isWarning(p.state) ? 1 : 0)
const drawn = computed(() => [...links.value].sort((a, b) => rank(a.pair) - rank(b.pair)))

const MARK: Record<PairState, string> = {
  same_ingredient: '2×', mentioned: '!', incomplete: '?', no_labels: '?', no_mention: '', waiting: '', failed: '?',
}
const legend = computed(() => {
  const here = new Set(pairs.value.map((p) => p.state))
  return (Object.keys(STATE_LABEL) as PairState[]).filter((s) => here.has(s))
})
const summary = computed(() => {
  const n = pairs.value.length
  if (pairs.value.some((p) => p.state === 'waiting')) return 'Reading the labels…'
  if (check.value.status === 'error') return "Some pairs weren't checked"
  const w = pairs.value.filter((p) => isWarning(p.state)).length
  // Without a label, or with only part of one, finding nothing is not a clear result.
  const unknown = pairs.value.filter((p) => p.state !== 'no_mention').length
  if (!w && unknown) return `Couldn't fully check ${unknown} of ${n} ${n === 1 ? 'pair' : 'pairs'}`
  if (!w) return 'No mentions found, but ask if unsure'
  return `${w} of ${n} ${n === 1 ? 'pair' : 'pairs'} to read about`
})
</script>

<template>
  <section class="stage" :class="across ? 'across' : 'down'" aria-label="Your medicines">
      <header class="status">
        <div>
          <button type="button" class="plain" @click="dispatch(setMode('search'))">Back to search</button>
          <h1>Can I take these together?</h1>
          <p class="summary" role="status">{{ count < 2 ? 'Add one more to compare' : summary }}</p>
          <p v-if="check.status === 'error'" class="problem" role="alert">
            {{ check.error }} <button type="button" class="text" @click="dispatch(checkPairs())">Check again</button>
          </p>
        </div>
        <ul class="legend">
          <li v-for="s in legend" :key="s">
            <span class="key" :class="s" aria-hidden="true"><svg width="44" height="8"><path d="M0 4H44" class="link" :class="s" /></svg><i>{{ MARK[s] }}</i></span>{{ STATE_LABEL[s] }}
          </li>
        </ul>
      </header>

    <div ref="root" class="bench" :class="{ fits }" :style="{ '--row': `${row}px`, '--down': `${down}px` }">
      <div ref="air" class="links">
        <svg aria-hidden="true">
          <!-- keyed by state too, so a link draws itself again when its answer arrives -->
          <path
            v-for="l in drawn" :key="l.pair.key + l.pair.state" class="link"
            :class="[l.pair.state, { open: l.pair.key === open?.key }]"
            :d="l.path" :style="{ d: `path('${l.path}')`, '--order': l.order }" pathLength="100"
          />
        </svg>
        <button
          v-for="l in links" :key="l.pair.key" type="button" class="knot"
          :class="[l.pair.state, { open: l.pair.key === open?.key }]"
          :style="{ transform: `translate(${l.x}px, ${l.y}px)`, '--order': l.order }"
          :aria-pressed="l.pair.key === open?.key"
          :aria-label="`${l.pair.a} and ${l.pair.b}: ${STATE_LABEL[l.pair.state]}`"
          :title="`${l.pair.a} + ${l.pair.b}`"
          @click="dispatch(selectPair(l.pair.key))"
        ><span :key="l.pair.state">{{ MARK[l.pair.state] }}</span></button>
      </div>

      <div v-show="across || count" class="foil" :class="{ scanning: check.status === 'checking' }">
        <TransitionGroup
          tag="ul" class="pockets" :css="false" :style="{ flexGrow: Math.max(count, 0.001) }"
          @enter="(el, done) => pillIn(el, done, count > 4)" @leave="pillOut"
        >
          <li v-for="m in medicines" :key="m.id" class="pocket" :class="{ lit: open?.ids.includes(m.id) }">
            <span class="well"><PillCapsule :parts="m.parts.length" /></span>
            <strong>{{ m.name }}</strong>
            <button type="button" class="pop" :aria-label="`Remove ${m.name}`" title="Remove" @click="dispatch(removeFromStrip(m.id))">
              <svg viewBox="0 0 12 12" aria-hidden="true"><path d="M2 2l8 8M10 2l-8 8" /></svg>
            </button>
          </li>
        </TransitionGroup>
        <div v-if="empties" class="pockets" aria-hidden="true" :style="{ flexGrow: empties }">
          <span v-for="i in empties" :key="i" class="pocket"><span class="well" /><strong>&nbsp;</strong></span>
        </div>
      </div>
    </div>
  </section>
</template>
