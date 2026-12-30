import { ArrowDown, LoaderCircle } from 'lucide-react'
import { useLayoutEffect, useState, type ReactNode } from 'react'
import { plural } from '../format'
import { useFollow } from '../hooks/useFollow'
import Button from '../ui/Button'

interface ScrollFeedProps {
  signal: unknown
  count: number
  stick?: number
  more: boolean
  onOlder: () => Promise<void>
  flush?: boolean
  children: ReactNode
}

export default function ScrollFeed({ signal, count, stick, more, onOlder, flush, children }: ScrollFeedProps) {
  const { box, inner, away, far, fresh, onScroll, toEnd, keepPosition } = useFollow(signal, count)
  const [loading, setLoading] = useState(false)
  useLayoutEffect(() => {
    if (stick) toEnd()
  }, [stick])
  const older = async () => {
    keepPosition()
    setLoading(true)
    await onOlder()
    setLoading(false)
  }
  const freshLabel = `${fresh} ${plural(fresh, ['новое', 'новых', 'новых'])}`
  const jump = 'absolute bottom-3 left-1/2 z-20 -translate-x-1/2 shadow-float'
  return (
    <div className="relative min-h-0 flex-1 bg-canvas">
      <div ref={box} onScroll={onScroll} data-testid="timeline" className={`h-full overflow-y-auto overscroll-contain ${flush ? 'pb-4' : 'px-3 pb-4 md:px-6'}`}>
        <div ref={inner} className="mx-auto max-w-[760px]">
          {more && (
            <div className="py-3 text-center">
              <Button disabled={loading} onClick={() => void older()}>
                {loading && <LoaderCircle size={16} className="animate-spin" aria-hidden />} Раньше
              </Button>
            </div>
          )}
          {children}
        </div>
      </div>
      {far && fresh === 0 && (
        <button type="button" aria-label="Вниз" onClick={toEnd} className={`focus-ring flex h-12 w-12 items-center justify-center rounded-full bg-surface text-ink ring-1 ring-line ${jump}`}>
          <ArrowDown size={22} aria-hidden />
        </button>
      )}
      {away && fresh > 0 && (
        <Button variant="tonal" icon={ArrowDown} onClick={toEnd} className={`rounded-full ring-1 ring-bright ${jump}`}>
          {freshLabel}
        </Button>
      )}
    </div>
  )
}
