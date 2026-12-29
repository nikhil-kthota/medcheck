import { onScopeDispose, ref } from 'vue'

export const calm = () => matchMedia('(prefers-reduced-motion: reduce)').matches

/** Where the last confirmed pill was, so it can fly from there into its pocket. */
export const takeOff: { rect: DOMRect | null } = { rect: null }

export function useMedia(query: string) {
  const m = matchMedia(query)
  const on = ref(m.matches)
  const update = () => (on.value = m.matches)
  m.addEventListener('change', update)
  onScopeDispose(() => m.removeEventListener('change', update))
  return on
}

/** The carton is scanned, then leaves its shelf and slides over to the help desk. */
export function flyToDesk(box: HTMLElement) {
  const desk = document.querySelector('.desk')?.getBoundingClientRect()
  if (calm() || !desk) return
  const at = box.getBoundingClientRect()
  const copy = box.cloneNode(true) as HTMLElement
  copy.setAttribute('aria-hidden', 'true')
  copy.inert = true
  copy.classList.add('scan')
  Object.assign(copy.style, { position: 'fixed', zIndex: '20', left: `${at.x}px`, top: `${at.y}px`, width: `${at.width}px`, height: `${at.height}px`, margin: '0' })
  document.body.append(copy)
  const wide = desk.left > at.left // on a phone the desk rises from below instead
  const dx = wide ? desk.left + desk.width / 2 - at.x - at.width / 2 : 0
  const dy = wide ? desk.height * 0.45 - at.y : innerHeight * 0.4
  copy.animate(
    [
      { transform: 'none', easing: 'cubic-bezier(.2,.8,.4,1)' },
      { transform: 'translateY(-26px) rotate(-5deg) scale(1.08)', offset: 0.22 },
      { transform: 'translateY(-28px) rotate(-4deg) scale(1.08)', offset: 0.42, easing: 'cubic-bezier(.5,0,.7,1)' },
      { transform: `translate(${dx}px, ${dy}px) rotate(8deg) scale(.7)`, opacity: 1, offset: 0.92 },
      { transform: `translate(${dx}px, ${dy + 30}px) rotate(10deg) scale(.6)`, opacity: 0 },
    ],
    { duration: 680 },
  ).onfinish = () => copy.remove()
}

/** The pill arcs over from the shelf, lands, and squashes into the foil. */
export function pillIn(el: Element, done: () => void, grow: boolean) {
  const from = takeOff.rect
  takeOff.rect = null
  const pill = el.querySelector('.pill')
  if (calm() || !pill) return done()
  if (grow) el.animate([{ flexGrow: 0.01 }, { flexGrow: 1 }], { duration: 420, easing: 'cubic-bezier(.3,.7,.2,1)' })
  const to = pill.getBoundingClientRect()
  const dx = from ? from.x + from.width / 2 - (to.x + to.width / 2) : 0
  const dy = from ? from.y + from.height / 2 - (to.y + to.height / 2) : -160
  const peak = Math.max(dy * 1.12 - 24, 24 - to.y) // stay on the screen
  pill.animate(
    [
      { transform: `translate(${dx}px, ${dy}px) rotate(-90deg) scale(.9)`, easing: 'cubic-bezier(.3,.1,.6,1)' },
      { transform: `translate(${dx * 0.45}px, ${peak}px) rotate(120deg)`, offset: 0.42, easing: 'cubic-bezier(.5,0,.9,.6)' },
      { transform: 'translate(0, 0) rotate(360deg) scale(1.16, .84)', offset: 0.8, easing: 'ease-out' },
      { transform: 'translate(0, 0) rotate(360deg) scale(.95, 1.06)', offset: 0.9 },
      { transform: 'translate(0, 0) rotate(360deg)' },
    ],
    { duration: 720 },
  ).onfinish = done
}

/** Popped out: up through the foil, then off the counter while the gap closes. */
export function pillOut(el: Element, done: () => void) {
  const pill = el.querySelector('.pill')
  if (calm() || !pill) return done()
  el.setAttribute('inert', '')
  pill.animate(
    [
      { transform: 'none', easing: 'cubic-bezier(.2,.8,.4,1)' },
      { transform: 'translateY(-90px) rotate(-60deg)', offset: 0.38, easing: 'cubic-bezier(.6,0,1,.7)' },
      { transform: 'translate(-40px, 420px) rotate(-300deg)' },
    ],
    { duration: 620, fill: 'forwards' },
  )
  el.querySelector('strong')?.animate([{ opacity: 1 }, { opacity: 0 }], { duration: 160, fill: 'forwards' })
  el.animate([{ flexGrow: 1 }, { flexGrow: 0.001 }], {
    duration: 320, delay: 300, easing: 'cubic-bezier(.3,.7,.2,1)', fill: 'forwards',
  }).onfinish = done
}
