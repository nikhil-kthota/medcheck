import { configureStore, createAsyncThunk, createSelector, createSlice, type PayloadAction } from '@reduxjs/toolkit'
import * as api from './api'
import { ApiError, type AskReport, type Finding, type Item, type Medicine, type SearchResult } from './api'
import { buildPairs, firstToRead, nameMap } from './pairs'

export const MAX_MEDICINES = 12
const PAGE = 40

interface SearchState {
  query: string
  country: string // empty means everywhere
  limit: number
  status: 'idle' | 'searching' | 'done' | 'error'
  request: string
  items: Item[]
  total: number
  close: boolean
  error: string
}

interface OpenedState {
  item: Item | null // shown at once, while the rest is looked up
  medicine: Medicine | null
  status: 'idle' | 'opening' | 'done' | 'error'
  request: string
  error: string
}

interface CheckState {
  status: 'idle' | 'checking' | 'done' | 'error'
  request: string
  findings: Finding[]
  error: string
  selected: string | null
}

interface AskState {
  status: 'idle' | 'asking' | 'done' | 'error'
  request: string
  question: string
  about: Medicine[]
  report: AskReport | null
  urgent: string
  error: string
}

interface DeskState {
  mode: 'search' | 'together'
  view: 'sheet' | 'question'
  open: boolean // only matters on small screens, where the desk slides over
}

type ThunkConfig = { state: RootState; rejectValue: { message: string; urgent?: string } }

const fail = (e: unknown) =>
  e instanceof ApiError
    ? { message: e.message, urgent: e.urgent }
    : { message: 'Something went wrong. Try again.' }

const runSearch = createAsyncThunk<SearchResult, void, ThunkConfig>('search/run', async (_, t) => {
  const { query, country, limit } = t.getState().search
  try {
    return await api.search(query, country, limit, t.signal)
  } catch (e) {
    return t.rejectWithValue(fail(e))
  }
})

export const openMedicine = createAsyncThunk<Medicine, Item, ThunkConfig>('opened/run', async (item, t) => {
  try {
    return await api.medicine(item.id, t.signal)
  } catch (e) {
    return t.rejectWithValue(fail(e))
  }
})

export const checkPairs = createAsyncThunk<Finding[], void, ThunkConfig>(
  'check/run',
  async (_, t) => {
    try {
      return (await api.check(t.getState().strip.map((m) => m.id), t.signal)).findings
    } catch (e) {
      return t.rejectWithValue(fail(e))
    }
  },
  { condition: (_, { getState }) => getState().strip.length > 1 },
)

export const askLabels = createAsyncThunk<AskReport, string, ThunkConfig>('ask/run', async (question, t) => {
  // Shown while the slower search is still running; the search repeats it if this fails.
  void api.urgent(question, t.signal).then(
    ({ urgent }) => urgent && t.dispatch(ask.actions.urgentFound({ request: t.requestId, urgent })),
    () => {},
  )
  const about = selectAsked(t.getState())
  t.dispatch(ask.actions.asked({ request: t.requestId, about }))
  try {
    return await api.ask(about.map((m) => m.id), question, t.signal)
  } catch (e) {
    return t.rejectWithValue(fail(e))
  }
})

const search = createSlice({
  name: 'search',
  initialState: {
    query: '', country: '', limit: PAGE, status: 'idle', request: '', items: [], total: 0, close: false, error: '',
  } as SearchState,
  reducers: {
    wanted(s, { payload }: PayloadAction<{ query?: string; country?: string }>) {
      Object.assign(s, payload)
      s.limit = PAGE
      if (!s.query.trim()) Object.assign(s, { status: 'idle', request: '', items: [], total: 0, close: false, error: '' })
    },
    moreWanted(s) {
      s.limit += PAGE
    },
  },
  extraReducers: (b) => {
    b.addCase(runSearch.pending, (s, { meta }) => {
      s.status = 'searching'
      s.request = meta.requestId
      s.error = ''
    })
      .addCase(runSearch.fulfilled, (s, { meta, payload }) => {
        if (s.request !== meta.requestId) return // an older search
        Object.assign(s, payload, { status: 'done' })
      })
      .addCase(runSearch.rejected, (s, { meta, payload }) => {
        if (meta.aborted || s.request !== meta.requestId) return
        Object.assign(s, { status: 'error', items: [], total: 0, close: false, error: payload?.message ?? fail(null).message })
      })
  },
})

const opened = createSlice({
  name: 'opened',
  initialState: { item: null, medicine: null, status: 'idle', request: '', error: '' } as OpenedState,
  reducers: {},
  extraReducers: (b) => {
    b.addCase(openMedicine.pending, (_, { meta }) => ({
      item: meta.arg, medicine: null, status: 'opening', request: meta.requestId, error: '',
    }))
      .addCase(openMedicine.fulfilled, (s, { meta, payload }) => {
        if (s.request !== meta.requestId) return
        s.status = 'done'
        s.medicine = payload
      })
      .addCase(openMedicine.rejected, (s, { meta, payload }) => {
        if (s.request !== meta.requestId) return
        s.status = 'error'
        s.error = payload?.message ?? fail(null).message
      })
  },
})

const strip = createSlice({
  name: 'strip',
  initialState: [] as Medicine[],
  reducers: {
    added(s, { payload }: PayloadAction<Medicine>) {
      if (s.length < MAX_MEDICINES && !s.some((m) => m.id === payload.id)) s.push(payload)
    },
    removed: (s, { payload }: PayloadAction<string>) => s.filter((m) => m.id !== payload),
  },
})

const check = createSlice({
  name: 'check',
  initialState: { status: 'idle', request: '', findings: [], error: '', selected: null } as CheckState,
  reducers: {
    selected(s, { payload }: PayloadAction<string>) {
      s.selected = payload
    },
  },
  extraReducers: (b) => {
    b.addCase(checkPairs.pending, (s, { meta }) => {
      s.status = 'checking'
      s.request = meta.requestId
      s.error = ''
    })
      .addCase(checkPairs.fulfilled, (s, { meta, payload }) => {
        if (s.request !== meta.requestId) return // an older list
        s.status = 'done'
        s.findings = payload
      })
      .addCase(checkPairs.rejected, (s, { meta, payload }) => {
        if (s.request !== meta.requestId) return
        s.status = 'error'
        s.error = payload?.message ?? fail(null).message
      })
      .addCase(strip.actions.removed, (s, { payload }) => {
        s.findings = s.findings.filter((f) => f.productA !== payload && f.productB !== payload)
        if (s.selected?.split('\u0000').includes(payload)) s.selected = null
      })
  },
})

const askInitial: AskState = {
  status: 'idle', request: '', question: '', about: [], report: null, urgent: '', error: '',
}

const ask = createSlice({
  name: 'ask',
  initialState: askInitial,
  reducers: {
    urgentFound(s, { payload }: PayloadAction<{ request: string; urgent: string }>) {
      if (s.request === payload.request) s.urgent = payload.urgent
    },
    asked(s, { payload }: PayloadAction<{ request: string; about: Medicine[] }>) {
      if (s.request === payload.request) s.about = payload.about
    },
    cleared: () => askInitial,
  },
  extraReducers: (b) => {
    b.addCase(askLabels.pending, (_, { meta }) => ({
      ...askInitial, status: 'asking', request: meta.requestId, question: meta.arg,
    }))
      .addCase(askLabels.fulfilled, (s, { meta, payload }) => {
        if (s.request !== meta.requestId) return
        s.status = 'done'
        s.report = payload
        s.urgent = payload.urgent || s.urgent
      })
      .addCase(askLabels.rejected, (s, { meta, payload }) => {
        if (s.request !== meta.requestId) return
        s.status = 'error'
        s.error = payload?.message ?? fail(null).message
        s.urgent = payload?.urgent || s.urgent
      })
      // Answers belong to the medicines they were asked about.
      .addCase(openMedicine.pending, () => askInitial)
      .addCase(strip.actions.removed, () => askInitial)
  },
})

const desk = createSlice({
  name: 'desk',
  initialState: { mode: 'search', view: 'sheet', open: false } as DeskState,
  reducers: {
    turnedTo(s, { payload }: PayloadAction<DeskState['view']>) {
      s.view = payload
    },
    modeSet(s, { payload }: PayloadAction<DeskState['mode']>) {
      s.mode = payload
      s.view = 'sheet'
      s.open = false
    },
    opened(s) {
      s.open = true
    },
    closed(s) {
      s.open = false
    },
  },
  extraReducers: (b) => {
    b.addCase(openMedicine.pending, () => ({ mode: 'search', view: 'sheet', open: true }))
      .addCase(check.actions.selected, () => ({ mode: 'together', view: 'sheet', open: true }))
      .addCase(askLabels.pending, (s) => {
        s.view = 'question'
      })
  },
})

export const { turnedTo: turnDesk, opened: openDesk, closed: closeDesk } = desk.actions
export const { selected: selectPair } = check.actions
export const { added: addToStrip } = strip.actions

export const makeStore = () =>
  configureStore({
    reducer: {
      search: search.reducer, opened: opened.reducer, strip: strip.reducer, check: check.reducer, ask: ask.reducer, desk: desk.reducer,
    },
  })

export const store = makeStore()
export type Store = ReturnType<typeof makeStore>
export type RootState = ReturnType<Store['getState']>
type Dispatch = Store['dispatch']
type GetState = Store['getState']

let running: { abort(): void } | undefined
/** Typing in the search always brings the shelves back. */
export const find = (want: { query?: string; country?: string }) => (dispatch: Dispatch, getState: GetState) => {
  dispatch(search.actions.wanted(want))
  if (getState().desk.mode !== 'search') dispatch(setMode('search'))
  running?.abort()
  if (!getState().search.query.trim()) return
  const run = dispatch(runSearch())
  running = run
  return run
}
export const findMore = () => (dispatch: Dispatch) => {
  dispatch(search.actions.moreWanted())
  return dispatch(runSearch())
}

export const setMode = (mode: DeskState['mode']) => (dispatch: Dispatch, getState: GetState) => {
  if (getState().desk.mode === mode) return
  dispatch(ask.actions.cleared()) // the two sides ask about different medicines
  dispatch(desk.actions.modeSet(mode))
}
/** Pairs are only checked when someone asks for it. */
export const checkTogether = () => (dispatch: Dispatch) => {
  dispatch(setMode('together'))
  return dispatch(checkPairs())
}
export const removeFromStrip = (id: string) => (dispatch: Dispatch, getState: GetState) => {
  const busy = getState().check.status === 'checking'
  dispatch(strip.actions.removed(id))
  if (!getState().strip.length) dispatch(setMode('search'))
  else if (busy) dispatch(checkPairs()) // the running check still lists it
}

const inStrip = (s: RootState) => s.strip
export const selectPairs = createSelector(
  [inStrip, (s: RootState) => s.check.findings, (s: RootState) => s.check.status === 'error'],
  buildPairs,
)
export const selectOpenPair = createSelector(
  [selectPairs, (s: RootState) => s.check.selected],
  (pairs, key) => pairs.find((p) => p.key === key) ?? firstToRead(pairs),
)
export const selectNames = createSelector([inStrip], nameMap)
/** Questions are about the open medicine, or about the whole strip when checking it. */
export const selectAsked = createSelector(
  [inStrip, (s: RootState) => s.opened.medicine, (s: RootState) => s.desk.mode],
  (all, one, mode) => (mode === 'together' ? all : one ? [one] : []),
)
