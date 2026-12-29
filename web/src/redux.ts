import { onScopeDispose, shallowRef, type Ref } from 'vue'
import { store, type RootState } from './store'

/** Redux has no official Vue binding; this keeps a ref in step with a selector. */
export function useSelector<T>(select: (s: RootState) => T): Readonly<Ref<T>> {
  const value = shallowRef(select(store.getState()))
  onScopeDispose(store.subscribe(() => (value.value = select(store.getState()))))
  return value
}

export const useDispatch = () => store.dispatch
