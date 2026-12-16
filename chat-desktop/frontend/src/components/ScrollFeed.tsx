import { ArrowDown, LoaderCircle } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { plural } from '../format'
import { useFollow } from '../hooks/useFollow'
import Button, { IconButton } from '../ui/Button'

interface ScrollFeedProps {
  signal: unknown
  count: number
  more: boolean
  onOlder: () => Promise<void>
  flush?: boolean
  children: ReactNode
}

export default function ScrollFeed({ signal, count, more, onOlder, flush, children }: ScrollFeedProps) {
  const { box, inner, away, fresh, onScroll, toEnd, keepPosition } = useFollow(signal, count)
  const [loading, setLoading] = useState(false)
  const older = async () => {
    keepPosition()
    setLoading(true)
    await onOlder()
    setLoading(false)
  }
  const freshLabel = `${fresh} ${plural(fresh, ['новое', 'новых', 'новых'])}`
  return (
    <div className="relative min-h-0 flex-1 bg-surface">
      <div ref={box} onScroll={onScroll} data-testid="timeline" className={`h-full overflow-y-auto overscroll-contain py-4 ${flush ? '' : 'px-4 md:px-6'}`}>
        <div ref={inner} className={`mx-auto max-w-[760px] ${flush ? '' : 'space-y-3'}`}>
          {more && (
            <div className="text-center">
              <Button disabled={loading} onClick={() => void older()}>
                {loading && <LoaderCircle size={16} className="animate-spin" aria-hidden />} Раньше
              </Button>
            </div>
          )}
          {children}
        </div>
      </div>
      {away && fresh === 0 && <IconButton icon={ArrowDown} label="Вниз" tone="tonal" onClick={toEnd} className="absolute bottom-3 right-3 shadow-float" />}
      {away && fresh > 0 && (
        <Button variant="tonal" icon={ArrowDown} onClick={toEnd} className="absolute bottom-3 right-3 shadow-float">
          {freshLabel}
        </Button>
      )}
    </div>
  )
}
