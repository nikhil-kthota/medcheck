import { afterEach, expect, test, vi } from 'vitest'
import type { Finding, Item } from './api'
import { buildPairs, firstToRead, highlight, isWarning, labelDate, pairKey } from './pairs'
import {
  addToStrip, askLabels, checkPairs, checkTogether, find, findMore, makeStore, openMedicine, removeFromStrip, selectAsked,
  selectOpenPair, selectPair, selectPairs, setMode,
} from './store'

const finding = (a: string, b: string, status: Finding['status']): Finding => ({
  productA: a, productB: b, ingredientA: a, ingredientB: b, status, points: [], evidence: [],
})
const item = (id: string): Item => ({ id, name: id.toUpperCase(), country: 'India' })
const medicine = (id: string) => ({ ...item(id), source: 'list', official: false, parts: [{ name: id }] })

/** A stand-in server where every pair is mentioned. */
function server(opts: { failPairs?: boolean; failOpen?: boolean } = {}) {
  const calls: [string, any][] = []
  vi.stubGlobal('fetch', async (url: string, init: RequestInit) => {
    const body = JSON.parse(init.body as string)
    calls.push([url, body])
    if (url === '/api/search') {
      if (body.query === 'slow') await new Promise((r) => setTimeout(r, 20))
      return Response.json({ items: [item(body.query)], total: 90, close: false })
    }
    if (url === '/api/medicine') {
      if (opts.failOpen) return Response.json({ error: 'source down' }, { status: 502 })
      if (body.id === 'slow') await new Promise((r) => setTimeout(r, 20))
      return Response.json(medicine(body.id))
    }
    if (url === '/api/urgent') return Response.json({ urgent: '' })
    if (opts.failPairs && url === '/api/check') return Response.json({ error: 'source down' }, { status: 502 })
    const ids = body.medicines as string[]
    return Response.json({ findings: ids.flatMap((a, i) => ids.slice(i + 1).map((b) => finding(a, b, 'mentioned'))), answers: [] })
  })
  return calls
}
const stripOf = (...ids: string[]) => {
  const s = makeStore()
  ids.forEach((id) => s.dispatch(addToStrip(medicine(id))))
  return s
}
afterEach(() => vi.unstubAllGlobals())

test('the newest search wins, and clearing the box brings the shelf back', async () => {
  server()
  const s = makeStore()
  const old = s.dispatch(find({ query: 'slow' }))
  await s.dispatch(find({ query: 'dolo' }))
  await old
  expect(s.getState().search).toMatchObject({ status: 'done', query: 'dolo', total: 90 })
  expect(s.getState().search.items[0]!.id).toBe('dolo')
  s.dispatch(find({ query: '' }))
  expect(s.getState().search).toMatchObject({ status: 'idle', items: [], total: 0 })
})

test('show more asks for a longer list, and a new country starts over', async () => {
  const calls = server()
  const s = makeStore()
  await s.dispatch(find({ query: 'dolo' }))
  await s.dispatch(findMore())
  await s.dispatch(find({ country: 'US' }))
  expect(calls.map(([, b]) => [b.country, b.limit])).toEqual([['', 40], ['', 80], ['US', 40]])
})

test('opening shows the last one picked, and never checks pairs', async () => {
  const calls = server()
  const s = makeStore()
  const old = s.dispatch(openMedicine(item('slow')))
  await s.dispatch(openMedicine(item('b')))
  await old
  expect(s.getState().opened.medicine!.id).toBe('b')
  s.dispatch(addToStrip(medicine('a')))
  s.dispatch(addToStrip(medicine('b')))
  s.dispatch(addToStrip(medicine('b')))
  expect(s.getState().strip).toHaveLength(2)
  expect(calls.some(([url]) => url === '/api/check')).toBe(false)
})

test('a medicine that could not be looked up is an error, not an empty sheet', async () => {
  server({ failOpen: true })
  const s = makeStore()
  await s.dispatch(openMedicine(item('a')))
  expect(s.getState().opened).toMatchObject({ status: 'error', error: 'source down', medicine: null })
})

test('check together sends IDs and shows names', async () => {
  const calls = server()
  const s = stripOf('a', 'b')
  await s.dispatch(checkTogether())
  expect(calls).toEqual([['/api/check', { medicines: ['a', 'b'] }]])
  expect(selectPairs(s.getState())[0]).toMatchObject({ state: 'mentioned', a: 'A', b: 'B', ids: ['a', 'b'] })
})

test('a failed check is shown as not checked, never as nothing found', async () => {
  server({ failPairs: true })
  const s = stripOf('a', 'b')
  await s.dispatch(checkTogether())
  expect(s.getState().check).toMatchObject({ status: 'error', error: 'source down' })
  expect(selectOpenPair(s.getState())!.state).toBe('failed')
})

test('removing a medicine during a check does not leave its pairs or a stuck state', async () => {
  server()
  const s = stripOf('a', 'b', 'c')
  s.dispatch(setMode('together'))
  const running = s.dispatch(checkPairs())
  s.dispatch(removeFromStrip('c'))
  await running
  await vi.waitFor(() => expect(s.getState().check.status).toBe('done'))
  expect(s.getState().check.findings).toHaveLength(1)
})

test('removing down to one medicine during a check settles, and none goes back to search', async () => {
  server()
  const s = stripOf('a', 'b')
  s.dispatch(setMode('together'))
  const running = s.dispatch(checkPairs())
  s.dispatch(removeFromStrip('b'))
  await running
  expect(selectPairs(s.getState())).toEqual([])
  s.dispatch(addToStrip(medicine('c')))
  await s.dispatch(checkTogether())
  expect(selectPairs(s.getState()).map((p) => p.state)).toEqual(['mentioned'])
  s.dispatch(removeFromStrip('a'))
  s.dispatch(removeFromStrip('c'))
  expect(s.getState().desk.mode).toBe('search')
})

test('questions are about the open medicine, or the whole strip when checking it', async () => {
  const calls = server()
  const s = stripOf('a', 'b')
  await s.dispatch(openMedicine(item('z')))
  await s.dispatch(askLabels('q'))
  expect(calls.at(-1)).toEqual(['/api/ask', { medicines: ['z'], question: 'q' }])
  s.dispatch(setMode('together'))
  expect(s.getState().ask.status).toBe('idle') // the old answer was about z
  expect(selectAsked(s.getState()).map((m) => m.id)).toEqual(['a', 'b'])
})

test('an urgent message shows while the label search is still running', async () => {
  vi.stubGlobal('fetch', (url: string) =>
    url === '/api/urgent' ? Promise.resolve(Response.json({ urgent: 'call 112' })) : new Promise(() => {}),
  )
  const s = makeStore()
  void s.dispatch(askLabels('I took too many tablets'))
  await vi.waitFor(() => expect(s.getState().ask).toMatchObject({ status: 'asking', urgent: 'call 112' }))
})

test('the desk turns to whatever the person just did', async () => {
  server()
  const s = makeStore()
  void s.dispatch(askLabels('q'))
  expect(s.getState().desk.view).toBe('question')
  await s.dispatch(openMedicine(item('a')))
  expect(s.getState().desk).toEqual({ mode: 'search', view: 'sheet', open: true })
  s.dispatch(selectPair('a\u0000b'))
  expect(s.getState().desk).toEqual({ mode: 'together', view: 'sheet', open: true })
  await s.dispatch(find({ query: 'dolo' }))
  expect(s.getState().desk.mode).toBe('search')
})

test('a combination shows its most important finding first', () => {
  const pairs = buildPairs(['a', 'b', 'c'].map((id) => ({ id, name: id })), [
    finding('a', 'b', 'no_mention'), finding('b', 'c', 'no_mention'), finding('b', 'c', 'mentioned'),
  ], false)
  expect(pairs.map((p) => p.state)).toEqual(['no_mention', 'waiting', 'mentioned'])
  expect(firstToRead(pairs)!.key).toBe(pairKey('b', 'c'))
  expect(isWarning('incomplete')).toBe(false)
})

test('highlighting keeps every word of the label', () => {
  const text = 'One  two.\nThree four. Five.'
  const marks = highlight(text, ['Three four.', 'four. Five.', 'not there'])
  expect(marks.map((m) => m.text).join('')).toBe('One two. Three four. Five.')
  expect(highlight('A b. C d. E.', ['A b.', 'C d.'])).toEqual([
    { text: 'A b. C d.', marked: true }, { text: ' E.', marked: false },
  ])
  expect(marks.filter((m) => m.marked).map((m) => m.text).join('')).toBe('Three four. Five.')
  expect(labelDate('20261218')).toBe('18 Dec 2026')
  expect(labelDate('202506')).toBe('Jun 2025')
})
