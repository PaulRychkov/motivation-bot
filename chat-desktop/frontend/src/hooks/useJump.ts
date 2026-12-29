import { useCallback, useEffect, useState } from 'react'

const litFor = 1_000

export function useJump() {
  const [target, setTarget] = useState<{ id: string } | null>(null)
  useEffect(() => {
    if (!target) return
    const timer = window.setTimeout(() => setTarget(null), litFor)
    return () => window.clearTimeout(timer)
  }, [target])
  const jump = useCallback((id: string) => {
    document.querySelector(`[data-message="${CSS.escape(id)}"]`)?.scrollIntoView({ block: 'center', behavior: 'smooth' })
    setTarget({ id })
  }, [])
  return { lit: target?.id ?? null, jump }
}
