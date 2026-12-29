<script setup lang="ts">
import { computed } from 'vue'
import { pillIn, pillOut } from './motion'
import PillCapsule from './PillCapsule.vue'
import { useDispatch, useSelector } from './redux'
import { checkTogether, removeFromStrip } from './store'

// The strip waits on the counter; checking it is a side trip from the search.
const dispatch = useDispatch()
const strip = useSelector((s) => s.strip)
const empties = computed(() => Math.max(2 - strip.value.length, 0))
</script>

<template>
  <section class="tray" aria-label="Check medicines together">
    <div class="pitch">
      <h2>Taking more than one?</h2>
      <p v-if="strip.length > 1">See what the labels say about taking these together.</p>
      <p v-else-if="strip.length">Open another medicine and add it here.</p>
      <p v-else>Open a medicine and add it to this strip.</p>
    </div>
    <div class="foil">
      <TransitionGroup tag="ul" class="pockets" :css="false" @enter="(el, done) => pillIn(el, done, false)" @leave="pillOut">
        <li v-for="m in strip" :key="m.id" class="pocket">
          <span class="well"><PillCapsule :parts="m.parts.length" /></span>
          <strong>{{ m.name }}</strong>
          <button type="button" class="pop" :aria-label="`Remove ${m.name}`" title="Remove" @click="dispatch(removeFromStrip(m.id))">
            <svg viewBox="0 0 12 12" aria-hidden="true"><path d="M2 2l8 8M10 2l-8 8" /></svg>
          </button>
        </li>
      </TransitionGroup>
      <span v-for="i in empties" :key="i" class="pocket" aria-hidden="true"><span class="well" /></span>
    </div>
    <button v-if="strip.length > 1" type="button" class="go" @click="dispatch(checkTogether())">Check together</button>
  </section>
</template>
