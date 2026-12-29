export interface Quoted {
  author: string
  preview: string
  onJump?: () => void
}

interface QuoteProps {
  quoted: Quoted
  mine: boolean
  oneLine?: boolean
}

export default function Quote({ quoted, mine, oneLine }: QuoteProps) {
  const { author, preview, onJump } = quoted
  const tone = mine ? 'bg-white/15 text-white' : 'bg-tint text-ink'
  const frame = `flex min-h-12 w-full min-w-0 gap-2 whitespace-normal rounded-ctl py-1 pl-2 pr-3 text-left text-sub ${tone}`
  const body = (
    <>
      <span aria-hidden className={`w-[3px] shrink-0 rounded-full ${mine ? 'bg-white' : 'bg-accent'}`} />
      <span className="flex min-w-0 flex-col justify-center">
        {author && <span className={`font-semibold ${mine ? 'text-white' : 'text-accent'}`}>{author}</span>}
        <span className={oneLine ? 'truncate' : 'clamp-2 whitespace-pre-line break-words'}>{preview}</span>
      </span>
    </>
  )
  if (!onJump) {
    return (
      <div data-testid="quote" className={frame}>
        {body}
      </div>
    )
  }
  return (
    <button type="button" data-testid="quote" onClick={onJump} className={`focus-ring ${frame}`}>
      {body}
    </button>
  )
}
