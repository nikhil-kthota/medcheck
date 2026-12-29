<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Part, Uses } from './api'
import { takeOff } from './motion'
import { vitamins } from './pairs'
import PillCapsule from './PillCapsule.vue'
import { useDispatch, useSelector } from './redux'
import { addToStrip, MAX_MEDICINES, openMedicine } from './store'
import UsesNote from './UsesNote.vue'

const dispatch = useDispatch()
const opened = useSelector((s) => s.opened)
const strip = useSelector((s) => s.strip)

const item = computed(() => opened.value.item!)
const med = computed(() => opened.value.medicine)
// The list already knows most contents, so they show before the lookup ends.
const parts = computed<Part[]>(() => med.value?.parts ?? item.value.contents ?? [])
const added = computed(() => strip.value.some((m) => m.id === item.value.id))
const full = computed(() => strip.value.length >= MAX_MEDICINES)
const waiting = computed(() => opened.value.status === 'opening')

const pill = ref<HTMLElement>()
function add() {
  takeOff.rect = pill.value?.querySelector('.pill')?.getBoundingClientRect() ?? null
  dispatch(addToStrip(med.value!))
}
const cap = (s: string) => vitamins(s.charAt(0).toUpperCase() + s.slice(1))
// A multivitamin can have twenty ingredients, and why it's used matters more.
const SHOWN = 8
const all = ref(false)
const shown = computed(() => (all.value || parts.value.length <= SHOWN + 2 ? parts.value : parts.value.slice(0, SHOWN)))
const partial = computed(() => (med.value ?? item.value).partial)
// One regulator text for the whole product says it better than one per ingredient.
const whole = computed<Uses | undefined>(() => med.value?.uses)
</script>

<template>
  <article class="paper sheet">
    <header>
      <span ref="pill" class="sample"><PillCapsule :parts="parts.length" /></span>
      <div>
        <h3>{{ item.name }}</h3>
        <p class="fine">
          <template v-if="item.country">{{ item.maker ? `${item.maker}, ` : 'Brand sold in the ' }}{{ item.country }}</template>
          <template v-else>An ingredient sold under many brand names</template>
          <template v-if="item.discontinued">. Listed as discontinued</template>
        </p>
      </div>
    </header>

    <section v-if="item.country">
      <h4>What's in it</h4>
      <p v-if="!parts.length && waiting">Looking it up…</p>
      <p v-else-if="!parts.length && med">We couldn't find what this one contains. Check the pack.</p>
      <ul v-else class="inside">
        <li v-for="(p, n) in shown" :key="p.name" :class="`s${n}`" :style="{ '--n': n % SHOWN }"><b>{{ cap(p.name) }}</b><span>{{ p.strength }}</span></li>
      </ul>
      <button v-if="shown.length < parts.length" type="button" class="text" @click="all = true">Show all {{ parts.length }} ingredients</button>
      <p v-if="partial" class="note">
        There is more in it than this.
        {{ item.id.startsWith('mk:') ? 'The page we used names only the main ingredients' : 'Our list cuts long recipes short' }}, so check the pack.
      </p>
    </section>

    <section>
      <h4>Why it's used</h4>
      <div v-if="waiting" class="searching" role="status">
        <p>Reading about it…</p>
        <i v-for="n in 4" :key="n" :style="{ '--n': n }" />
      </div>
      <p v-else-if="opened.status === 'error'" class="problem" role="alert">
        {{ opened.error }} <button type="button" class="text" @click="dispatch(openMedicine(item))">Try again</button>
      </p>
      <UsesNote v-else-if="whole" :uses="whole" />
      <template v-else-if="med">
        <div v-for="p in med.parts" :key="p.name" class="use">
          <h5 v-if="med.parts.length > 1 || p.knownAs">
            {{ cap(p.name) }}<small v-if="p.knownAs"> called {{ p.knownAs }} in the US</small>
          </h5>
          <UsesNote v-if="p.uses" :uses="p.uses" />
          <p v-else-if="p.unavailable">A source couldn't be reached, so we can't say. Open it again in a minute.</p>
          <p v-else>
            We have no official text on what this is for.
            <template v-if="p.group">It belongs to this group: {{ p.group }}.</template>
            Ask a pharmacist.
          </p>
        </div>
      </template>
    </section>

    <footer v-if="med">
      <button v-if="added" type="button" class="plain" disabled>In your strip</button>
      <button v-else type="button" class="plain" :disabled="full || !med.parts.length" @click="add">
        {{ full ? 'Your strip is full' : 'Add to my strip' }}
      </button>
      <p class="fine">
        Contents from <a v-if="med.sourceUrl" :href="med.sourceUrl" target="_blank" rel="noopener noreferrer">{{ med.source }}</a>
        <template v-else>{{ med.source }}</template>.
        <template v-if="!med.official"> It isn't an official source, so compare it with your pack.</template>
      </p>
    </footer>
  </article>
</template>
