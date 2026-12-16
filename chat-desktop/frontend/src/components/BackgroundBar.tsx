import Button from '../ui/Button'

export default function BackgroundBar({ onDiscuss }: { onDiscuss: () => void }) {
  return (
    <div className="flex min-h-14 shrink-0 items-center gap-2 border-t border-line bg-surface pb-safe pl-4 pr-2">
      <p className="min-w-0 flex-1 text-sub text-muted">Только чтение</p>
      <Button onClick={onDiscuss}>Обсудить в диалоге</Button>
    </div>
  )
}
