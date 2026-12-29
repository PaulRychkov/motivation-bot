import { Reply as ReplyIcon, X } from 'lucide-react'
import { useBack } from '../back'
import { authorOf, type Reply } from '../model/reply'
import { IconButton } from '../ui/Button'
import Quote from './Quote'

export default function ReplyBar({ reply, onCancel }: { reply: Reply; onCancel: () => void }) {
  useBack(true, onCancel)
  const quoted = { author: authorOf(reply.role), preview: reply.preview.split('\n')[0] }
  return (
    <div data-testid="reply-bar" className="flex items-center gap-3 pb-1 pl-4 pr-2 pt-2 md:pl-6 md:pr-4">
      <ReplyIcon size={20} className="shrink-0 text-accent" aria-hidden />
      <div className="min-w-0 flex-1">
        <Quote quoted={quoted} mine={false} oneLine />
      </div>
      <IconButton icon={X} label="Не отвечать" onMouseDown={(e) => e.preventDefault()} onClick={onCancel} />
    </div>
  )
}
