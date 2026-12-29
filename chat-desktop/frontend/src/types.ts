export interface Tokens {
  prompt_tokens: number
  completion_tokens: number
  cached_tokens: number
  cost_usd: number
  reasoning_tokens?: number
}

export type StepKind = 'model' | 'tool' | 'skill' | 'check' | 'message' | 'form' | 'log'
export type RunStatus = 'running' | 'done' | 'skipped' | 'failed'

export interface LabelledValue {
  label: string
  value: string
}

export interface Step extends Tokens {
  id: string
  run_id: string
  seq: number
  kind: StepKind
  name: string
  started_at: string
  duration_ms: number
  title?: string
  summary?: string
  model?: string
  attempts?: number
  side_effect?: boolean
  error?: string
  details?: boolean
  input?: string
  output?: string
  thinking?: string
  request?: LabelledValue[]
  response?: LabelledValue[]
  raw_error?: string
  truncated?: boolean
}

export interface ClassTotal {
  class: string
  title?: string
  minutes: number
  percent?: number
}

export interface HourLine {
  from: string
  to: string
  parts?: { class: string; minutes: number; top?: string }[]
}

export interface ScorePart {
  key?: string
  title: string
  points: number
  max: number
  detail?: string
}

export interface ActivityLine {
  name: string
  source?: string
  class?: string
  minutes: number
}

export interface EffortLine {
  title: string
  done_minutes: number
  goal_minutes: number
  closed?: boolean
}

export interface FoodLine {
  meals: number
  kcal: number
  kcal_goal?: number
  protein: number
  protein_goal?: number
}

export interface BlindLine {
  what: string
  reason?: string
  remedy?: string
}

export interface DayReport {
  date?: string
  weekday?: string
  from?: string
  to?: string
  window_minutes?: number
  target_minutes?: number
  classes?: ClassTotal[]
  productive_minutes?: number
  preliminary?: boolean
  coverage_percent?: number
  score?: number | null
  score_parts?: ScorePart[] | null
  activities?: ActivityLine[]
  hours?: HourLine[]
  wake?: string
  wake_source?: string
  work_from?: string
  work_to?: string
  efforts?: EffortLine[] | null
  food?: FoodLine | null
  blind?: BlindLine[] | null
}

export interface RunData {
  day_report?: DayReport
  good?: string
  bad?: string
  tomorrow?: string
  headline?: string
}

export interface Run extends Tokens {
  id: string
  thread: string
  kind: string
  title: string
  status: RunStatus
  result: string
  model: string
  model_calls: number
  tool_calls: number
  started_at: string
  finished_at: string | null
  repeats?: number
  last_at?: string | null
  data?: RunData | null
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
  buttons?: MessageButton[] | null
  reply_to_id?: string | null
  created_at: string
}

export interface MessageButton {
  text: string
  data: string
}

export interface Thread extends Tokens {
  id: string
  title: string
  about: string
  writable: boolean
  last_at: string | null
  last_title?: string
  last_status?: RunStatus | ''
  running?: boolean | number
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
