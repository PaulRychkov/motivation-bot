import { useEffect, useRef } from 'react'

export function useBack(active: boolean, close: () => void): void {
  const act = useRef(close)
  act.current = close
  useEffect(() => {
    if (!active) return
    const onBack = (e: Event) => {
      e.preventDefault()
      act.current()
    }
    const onKey = (e: KeyboardEvent) => e.key === 'Escape' && act.current()
    window.addEventListener('app-back', onBack)
    window.addEventListener('keydown', onKey)
    return () => {
      window.removeEventListener('app-back', onBack)
      window.removeEventListener('keydown', onKey)
    }
  }, [active])
}
