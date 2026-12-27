// Жалобы на пользователей: категории, причины и подписи. Чистый модуль (без Vue).
// Те же правила проверяет сервер (db.CreateComplaint), он же говорит, что доступно в жалобе на конкретного
// пользователя (GET /api/users/{id}/complaint-options).

export const COMPLAINT_DESC_MIN = 10 // совпадает с model.ComplaintDescMin
export const COMPLAINT_DESC_MAX = 2000
export const COMPLAINT_MAX_IMAGES = 5

const OTHER = { type: 'other', label: 'Другое' }

// Совпадает с model.ComplaintCategories; hint и placeholder — только для формы
export const COMPLAINT_CATEGORIES = [
  {
    id: 'chat',
    label: 'Общение в чате',
    hint: 'Оскорбления, спам, обман в переписке',
    placeholder: 'Что именно написал пользователь и когда',
    types: [
      { type: 'insult', label: 'Оскорбления или угрозы' },
      { type: 'spam', label: 'Спам или реклама' },
      { type: 'fraud', label: 'Мошенничество' },
      OTHER
    ]
  },
  {
    id: 'auction',
    label: 'Аукцион',
    hint: 'Для продавца и участников завершённых торгов',
    placeholder: 'Когда договаривались и что пошло не так',
    types: [
      { type: 'no_contact', label: 'Не вышел на связь' },
      { type: 'suspicious_bids', label: 'Подозрительные ставки' },
      { type: 'prohibited_item', label: 'Запрещённый товар' },
      OTHER
    ]
  },
  {
    id: 'profile',
    label: 'Профиль',
    hint: 'Неприемлемый никнейм, чужое имя',
    placeholder: 'Чем никнейм нарушает правила или за кого выдаёт себя пользователь',
    types: [
      { type: 'bad_username', label: 'Неприемлемый никнейм' },
      { type: 'impersonation', label: 'Выдаёт себя за другого' },
      OTHER
    ]
  },
  {
    id: 'other',
    label: 'Прочее',
    hint: 'Всё, что не подошло выше',
    placeholder: 'Опишите ситуацию',
    types: [OTHER]
  }
]

const categoryOf = (id) => COMPLAINT_CATEGORIES.find((c) => c.id === id)

export const categoryLabel = (id) => categoryOf(id)?.label || id || ''

// Категория и причина одной строкой: «Аукцион: не вышел на связь»; у «Другого» — только категория
export function complaintTitle(category, type) {
  const c = categoryOf(category)
  if (!c) return category || ''
  const t = type === 'other' ? null : c.types.find((x) => x.type === type)
  return t ? `${c.label}: ${t.label[0].toLowerCase()}${t.label.slice(1)}` : c.label
}

// Причины для формы. У аукциона они зависят от лота: кто из двоих продавец, кто победитель (lot.types с сервера).
export function typesFor(category, lot) {
  const all = categoryOf(category)?.types || []
  if (category !== 'auction') return all
  return lot ? all.filter((t) => lot.types.includes(t.type)) : []
}

// Почему по этой категории сейчас нельзя пожаловаться; пустая строка — можно.
export function categoryUnavailable(category, options) {
  if (options.open.includes(category)) return 'Ваша жалоба этой категории уже на рассмотрении. Новую можно подать после решения.'
  if (category === 'chat' && !options.hasChat) return 'С этим пользователем у вас нет переписки.'
  if (category === 'auction' && !options.lots.length) {
    return 'Нет завершённых торгов, где вы оба участвовали и по которым вы ещё не жаловались. Жалоба на аукцион доступна только продавцу и тем, кто делал ставки.'
  }
  return ''
}

export const COMPLAINT_STATUSES = [
  { id: 'open', name: 'Ждут рассмотрения' },
  { id: 'accepted', name: 'Принятые' },
  { id: 'rejected', name: 'Отклонённые' },
  { id: '', name: 'Все' }
]

const STATUS_TEXT = { open: 'На рассмотрении', accepted: 'Принята', rejected: 'Отклонена' }
const STATUS_CLASS = { open: 'pending', accepted: 'cancelled', rejected: 'neutral' }

export const complaintStatusText = (s) => STATUS_TEXT[s] || s
export const complaintStatusClass = (s) => STATUS_CLASS[s] || 'neutral'

const TERMINAL = ['finished', 'cancelled']

// На кого со страницы лота вести в форму жалобы: победителя ведём на продавца, продавца — на победителя,
// остальных участников — на продавца. null — торги не закончились или me в них не участвовал.
export function complaintTarget(lot, bids, me) {
  if (!lot || !me || !TERMINAL.includes(lot.status)) return null
  if (lot.authorId === me) {
    const top = (bids || []).find((b) => b.userId === lot.leaderId) || (bids || [])[0]
    return top ? { id: top.userId, username: top.username } : null
  }
  if (!(bids || []).some((b) => b.userId === me)) return null
  return { id: lot.authorId, username: lot.authorUsername }
}

// Текст ошибки описания; пустая строка — подходит.
export function checkDescription(text) {
  const n = [...String(text || '').trim()].length
  if (n < COMPLAINT_DESC_MIN) return `Опишите, что произошло: не меньше ${COMPLAINT_DESC_MIN} символов`
  if (n > COMPLAINT_DESC_MAX) return `Не больше ${COMPLAINT_DESC_MAX} символов`
  return ''
}

// Итог рассмотрения одной строкой: «рейтинг −3, заморозка до …».
export function complaintOutcome(c, formatDate) {
  if (!c || c.status === 'open') return ''
  if (c.status === 'rejected') return 'Жалоба отклонена'
  const parts = []
  if (c.ratingDelta) parts.push('рейтинг ' + String(c.ratingDelta).replace('-', '−'))
  if (c.sanction === 'freeze') parts.push(c.sanctionUntil ? 'заморозка до ' + formatDate(c.sanctionUntil) : 'бессрочная заморозка')
  if (c.sanction === 'block') parts.push('блокировка аккаунта')
  return parts.length ? 'Жалоба принята: ' + parts.join(', ') : 'Жалоба принята без санкций'
}
