export interface Tokens {
  prompt_tokens: number
  completion_tokens: number
  cached_tokens: number
  cost_usd: number
}

export interface Step extends Tokens {
  id: string
  run_id: string
  seq: number
  kind: 'model' | 'tool' | 'skill' | 'check' | 'message' | 'form' | 'log'
  name: string
  input: string
  output: string
  thinking: string
  error: string
  started_at: string
  duration_ms: number
}

export interface Run extends Tokens {
  id: string
  thread: string
  kind: string
  title: string
  status: 'running' | 'done' | 'skipped' | 'failed'
  result: string
  model: string
  model_calls: number
  tool_calls: number
  started_at: string
  finished_at: string | null
  steps?: Step[]
}

export interface FormButton {
  text: string
  act: string
  on?: boolean
  main?: boolean
}

export interface FormTable {
  head: string[]
  rows: string[][]
  total?: string[]
}

export interface FormView {
  kind: string
  title: string
  text?: string
  table?: FormTable
  note?: string
  rows: FormButton[][] | null
}

export interface FormCard {
  id: string
  kind: string
  status: 'open' | 'done' | 'cancelled'
  view: FormView
  text: string
}

export interface Message {
  id: string
  role: 'user' | 'assistant'
  content: string | null
  origin: 'dialog' | 'background' | 'button' | 'form'
  run_id: string | null
  form_id?: string | null
  attachments?: string[] | null
  original_content?: string | null
  edited_at?: string | null
  deleted_at?: string | null
  form?: FormCard | null
  created_at: string
}

export interface Thread extends Tokens {
  id: string
  title: string
  about: string
  writable: boolean
  last_at: string | null
  runs: number
}

export interface Period extends Tokens {
  since: string
  model_calls: number
}

export interface ModelUsage extends Tokens {
  model: string
  model_calls: number
}

export interface Usage {
  today: Period
  month: Period
  models: ModelUsage[] | null
}

export interface ChatEvent {
  type: 'message' | 'run' | 'step' | 'form'
  message?: Message
  run?: Run
  step?: Step
  form?: FormCard
}

export interface Page {
  messages: Message[]
  runs: Run[]
}
