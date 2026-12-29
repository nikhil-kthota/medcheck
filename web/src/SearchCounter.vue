<script setup lang="ts">
import { onMounted, ref, watch } from 'vue'
import NeonCross from './NeonCross.vue'
import { useDispatch, useSelector } from './redux'
import { find, openMedicine } from './store'

const dispatch = useDispatch()
const search = useSelector((s) => s.search)
const text = ref('')
const field = ref<HTMLInputElement>()
const COUNTRIES = [['', 'All'], ['India', 'India'], ['US', 'US'], ['Canada', 'Canada'], ['Europe', 'Europe']] as const

let wait = 0
watch(text, (query) => {
  clearTimeout(wait)
  wait = window.setTimeout(() => dispatch(find({ query })), 140)
})

// Enter opens the best match without waiting for the pause after typing.
async function enter() {
  clearTimeout(wait)
  if (!text.value.trim()) return
  await dispatch(find({ query: text.value }))
  const best = search.value.items[0]
  if (best && search.value.status === 'done' && !search.value.close) dispatch(openMedicine(best))
}
onMounted(() => matchMedia('(min-width: 1000px)').matches && field.value?.focus({ preventScroll: true }))
</script>

<template>
  <form class="finder" role="search" @submit.prevent="enter">
    <NeonCross />
    <div>
      <label for="medicine">Search for a medicine</label>
      <input
        id="medicine" ref="field" v-model="text" type="search" maxlength="60" autocomplete="off" autocapitalize="off"
        spellcheck="false" placeholder="Brand or ingredient"
      />
      <div class="places" role="group" aria-label="Where it is sold">
        <button
          v-for="[value, name] in COUNTRIES" :key="name" type="button" :aria-pressed="search.country === value"
          @click="dispatch(find({ country: value }))"
        >{{ name }}</button>
      </div>
    </div>
  </form>
</template>
