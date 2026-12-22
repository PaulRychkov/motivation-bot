import { LoaderCircle } from 'lucide-react'
import { useEffect, useState } from 'react'

const graceMs = 800

export default function ConnectionLine({ live }: { live: boolean }) {
  const [lost, setLost] = useState(false)
  useEffect(() => {
    if (live) {
      setLost(false)
      return
    }
    const timer = window.setTimeout(() => setLost(true), graceMs)
    return () => window.clearTimeout(timer)
  }, [live])
  if (!lost) return null
  return (
    <p role="status" className="flex h-8 shrink-0 items-center justify-center gap-2 border-b border-line bg-fill text-sub text-ink">
      <LoaderCircle size={16} className="animate-spin text-accent" aria-hidden />
      Нет связи, подключаюсь заново
    </p>
  )
}
