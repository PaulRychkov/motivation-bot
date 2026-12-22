const toolTitles: Record<string, [string, string?]> = {
  get_journal: ['Читаю журнал', 'за'],
  read_chat: ['Читаю переписку'],
  edit_message: ['Исправляю своё сообщение'],
  delete_message: ['Удаляю своё сообщение'],
  get_profile: ['Смотрю профиль'],
  update_profile: ['Сохраняю настройки профиля'],
  list_pending_interventions: ['Смотрю неотвеченные напоминания'],
  set_intervention_outcome: ['Отмечаю реакцию на напоминание'],
  save_note: ['Запоминаю заметку'],
  get_effectiveness_stats: ['Смотрю, что сработало'],
  get_phone_activity: ['Смотрю активность телефона'],
  study_overview: ['Смотрю учёбу', 'за'],
  report_event: ['Записываю время события'],
  mute_nudges: ['Отключаю напоминания о работе'],
  get_day_report: ['Читаю отчёт', 'за'],
  list_recent_interventions: ['Смотрю недавние напоминания'],
  ask_choice: ['Показываю вопрос с кнопками'],
  log_workout: ['Записываю тренировку'],
  ask_workout: ['Показываю форму тренировки'],
  log_meal: ['Записываю еду'],
  show_dishes: ['Показываю карточки блюд'],
  health_knowledge: ['Ищу в справочнике по здоровью'],
  research_search: ['Ищу в исследованиях'],
  pomodoro_status: ['Смотрю таймер'],
  pomodoro_start: ['Запускаю помидор'],
  pomodoro_control: ['Переключаю таймер'],
  pomodoro_plan: ['Обновляю план помидоров'],
  pomodoro_set_slot: ['Меняю слот плана'],
  pomodoro_get_settings: ['Смотрю настройки помидоров'],
  pomodoro_update_settings: ['Сохраняю настройки помидоров'],
  pomodoro_sessions: ['Смотрю сессии помидоров', 'за'],
  pomodoro_relabel_session: ['Переподписываю сессию'],
  pomodoro_presets: ['Обновляю пресеты помидоров'],
  pomodoro_activity: ['Смотрю активность за ноутбуком'],
  tasks_list_day: ['Смотрю задачи', 'на'],
  tasks_find: ['Ищу задачу'],
  tasks_create_task: ['Создаю задачу'],
  tasks_update_task: ['Изменяю задачу'],
  tasks_delete_task: ['Удаляю задачу'],
  tasks_mark: ['Отмечаю задачу'],
  tasks_reschedule_missed: ['Переношу пропущенные дни'],
  tasks_topics: ['Обновляю темы'],
  sport_overview: ['Смотрю спорт'],
  set_program: ['Сохраняю программу тренировок'],
  nutrition_overview: ['Смотрю питание'],
  food_search: ['Ищу продукт'],
  body_overview: ['Смотрю показатели тела'],
  log_body: ['Записываю вес'],
  set_profile: ['Сохраняю данные о теле'],
  list_goals: ['Смотрю цели'],
  save_goal: ['Записываю цель'],
  delete_record: ['Удаляю запись'],
  switch_section: ['Переключаю раздел приложения'],
  open_skill: ['Открываю навык'],
}

const changingTools = new Set([
  'edit_message',
  'delete_message',
  'update_profile',
  'set_intervention_outcome',
  'save_note',
  'report_event',
  'mute_nudges',
  'log_workout',
  'log_meal',
  'pomodoro_start',
  'pomodoro_control',
  'pomodoro_plan',
  'pomodoro_set_slot',
  'pomodoro_update_settings',
  'pomodoro_relabel_session',
  'pomodoro_presets',
  'tasks_create_task',
  'tasks_update_task',
  'tasks_delete_task',
  'tasks_mark',
  'tasks_reschedule_missed',
  'tasks_topics',
  'set_program',
  'log_body',
  'set_profile',
  'save_goal',
  'delete_record',
])

export const skillTitles: Record<string, string> = {
  day: 'День',
  goals: 'Цели',
  nutrition: 'Питание',
  pomodoro: 'Помидоры',
  settings: 'Настройки',
  sport: 'Спорт',
  tasks: 'Задачи',
}

const runKinds: Record<string, string> = {
  dialog: 'Ответ в чате',
  order: 'Ответ на просьбу',
  morning_plan: 'Утренний план',
  evening_review: 'Вечерний итог',
  day_report: 'Отчёт о дне',
  deadline_reminder: 'Напоминание о сроке',
  praise: 'Похвала',
  free_ping: 'Свободное сообщение',
  question: 'Вопрос',
  self_review: 'Проверка своих сообщений',
  activity_recent: 'Телефон за последние часы',
  phone_limit: 'Лимит отвлечений исчерпан',
  work_nudge: 'Дела стоят, телефон в руках',
  stall_nudge: 'Работа стоит',
  laptop_rest: 'Отдых за ноутбуком',
  meeting_soon: 'Скоро событие',
  meeting_start: 'Событие начинается',
  meeting_no_pomodoro: 'Событие идёт без помидора',
  meeting_resume: 'Обещанное начало',
  body: 'Показатели тела с телефона',
  survey: 'Опрос о тренировке',
  correction: 'Исправил своё сообщение',
  workout: 'Тренировка с браслета',
  day_start: 'Граница дня',
  watch: 'Наблюдение',
  plan: 'План дня',
  data: 'Обмен данными',
}

export const hasCyrillic = (text: string) => /[а-яё]/i.test(text)

export function toolTitle(name: string, date: string | undefined): string | null {
  const known = toolTitles[name]
  if (!known) return null
  const [base, preposition] = known
  return preposition && date ? `${base} ${preposition} ${date}` : base
}

export const isChangingTool = (name: string) => changingTools.has(name)

export function kindTitle(kind: string): string | null {
  const base = kind.split(':')[0]
  return runKinds[base] ?? null
}

export const checkTitles: Record<string, string> = {
  '': 'Проверка перед отправкой',
  'сверка с данными': 'Сверка цифр с данными',
}
