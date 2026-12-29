<script setup lang="ts">
import { computed, ref } from 'vue'
import DeskAnswers from './DeskAnswers.vue'
import MedicineSheet from './MedicineSheet.vue'
import PairLeaflet from './PairLeaflet.vue'
import { useDispatch, useSelector } from './redux'
import { askLabels, closeDesk, selectAsked, selectOpenPair, turnDesk } from './store'

defineProps<{ small: boolean }>()
const dispatch = useDispatch()
const opened = useSelector((s) => s.opened)
const about = useSelector(selectAsked)
const pair = useSelector(selectOpenPair)
const ask = useSelector((s) => s.ask)
const desk = useSelector((s) => s.desk)
const together = computed(() => desk.value.mode === 'together')
const sheet = computed(() => (together.value ? !!pair.value : !!opened.value.item))
const view = computed(() => (sheet.value ? desk.value.view : 'question'))
const shut = computed(() => !together.value && !opened.value.item)
const topic = computed(() => (about.value.length === 1 ? about.value[0]!.name : together.value ? 'these medicines' : 'this medicine'))

const text = ref('')
const rings = ref(0)
function send(q = text.value) {
  if (!q.trim() || !about.value.length || ask.value.status === 'asking') return
  text.value = q
  rings.value++
  dispatch(askLabels(q.trim()))
}
</script>

<template>
  <aside class="desk" aria-labelledby="desk-title">
    <div class="booth" :inert="shut">
      <header>
        <h2 id="desk-title">Help desk</h2>
        <button v-if="small" type="button" class="back plain" @click="dispatch(closeDesk())">{{ together ? 'Back to strip' : 'Back to search' }}</button>
        <div v-if="sheet" class="tabs" role="group" aria-label="Show">
          <button type="button" :aria-pressed="view === 'sheet'" @click="dispatch(turnDesk('sheet'))">{{ together ? 'This pair' : 'About' }}</button>
          <button type="button" :aria-pressed="view === 'question'" @click="dispatch(turnDesk('question'))">Questions</button>
        </div>
        <p class="fine">From medicine databases and labels, not a person.</p>
      </header>

      <div class="window">
        <Transition name="paper" mode="out-in">
          <MedicineSheet v-if="view === 'sheet' && !together" :key="opened.item?.id" />
          <PairLeaflet v-else-if="view === 'sheet' && pair" :key="pair.key + pair.state" :pair="pair" />
          <DeskAnswers v-else :key="`q-${ask.request}`" @ask="send" />
        </Transition>
      </div>

      <form class="ask" :class="{ low: !together }" @submit.prevent="send()">
        <label for="question">Ask about {{ topic }}</label>
        <div class="row">
          <input id="question" v-model="text" maxlength="100" autocomplete="off" placeholder="Can I drink alcohol?" />
          <button type="submit" class="bell go" :disabled="ask.status === 'asking' || !about.length">
            <svg :key="rings" :class="{ rung: rings }" viewBox="0 0 24 20" aria-hidden="true">
              <path class="dome" d="M3 14a9 9 0 0118 0z" /><path d="M1 17h22M12 5V2M10 2h4" />
            </svg>
            Ask
          </button>
        </div>
      </form>
    </div>

    <div class="shutter" :class="{ up: !shut }" :aria-hidden="!shut">
      <p><strong>Help desk</strong> Pick a medicine to see what's in it and why it's used.</p>
    </div>
  </aside>
</template>
