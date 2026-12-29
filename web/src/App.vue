<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import BlisterStrip from './BlisterStrip.vue'
import HelpDesk from './HelpDesk.vue'
import SearchCounter from './SearchCounter.vue'
import ShelfWall from './ShelfWall.vue'
import StripTray from './StripTray.vue'
import { useMedia } from './motion'
import { isWarning } from './pairs'
import { useDispatch, useSelector } from './redux'
import { closeDesk, openDesk, selectPairs } from './store'

const dispatch = useDispatch()
const together = computed(() => desk.value.mode === 'together')
const pairs = useSelector(selectPairs)
const desk = useSelector((s) => s.desk)

// Wide screens show everything at once. On small ones the desk slides over the counter.
const small = useMedia('(max-width: 999px)')
const covered = computed(() => small.value && desk.value.open)
const dock = ref<HTMLButtonElement>()
watch(covered, async (on) => {
  await nextTick()
  if (on) document.querySelector<HTMLElement>('.desk .back')?.focus({ preventScroll: true })
  else if (small.value) (dock.value ?? document.querySelector<HTMLElement>('.carton.out'))?.focus({ preventScroll: true })
})
const toRead = computed(() => pairs.value.filter((p) => isWarning(p.state)).length)
</script>

<template>
  <div class="pharmacy" @keydown.esc="covered && dispatch(closeDesk())">
    <main class="front" :inert="covered">
      <SearchCounter />
      <Transition name="turn" mode="out-in">
        <BlisterStrip v-if="together" />
        <div v-else class="shop"><ShelfWall /><StripTray /></div>
      </Transition>
    </main>

    <HelpDesk :class="{ over: covered }" :inert="small && !covered" :small="small" />

    <footer :inert="covered">
      <button v-if="together" ref="dock" type="button" class="dock go" @click="dispatch(openDesk())">
        {{ toRead ? `Read about ${toRead} ${toRead === 1 ? 'pair' : 'pairs'}, or ask` : 'Go to the help desk' }}
      </button>
      <p>For information only, and it can miss things. Don't start, stop or change a medicine because of it. Ask your doctor or pharmacist.</p>
      <details>
        <summary>Emergency and privacy</summary>
        <div>
          <p>In an emergency in India, call <a href="tel:112">112</a>.</p>
          <p>
            Searches and questions go only to the server running this page, which doesn't save them. Medicine names are
            looked up in US government databases, without your question. Your strip goes away when you close this tab.
          </p>
        </div>
      </details>
    </footer>
  </div>
</template>
