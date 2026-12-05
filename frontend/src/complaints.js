// Жалобы на участников торгов: правила формы и подписи. Чистый модуль (без Vue).
// Те же правила проверяет сервер (db.CreateComplaint); здесь они нужны, чтобы не предлагать заведомо
// недопустимое: например, «не вышел на связь» — только между продавцом и победителем.

export const COMPLAINT_DESC_MIN = 10 // совпадает с model.ComplaintDescMin
export const COMPLAINT_DESC_MAX = 2000
export const COMPLAINT_MAX_IMAGES = 5

export const COMPLAINT_TYPES = [
  { type: 'no_contact', label: 'Не вышел на связь' },
  { type: 'suspicious_bids', label: 'Подозрительные ставки' },
  { type: 'prohibited_item', label: 'Запрещённый товар' },
  { type: 'other', label: 'Прочее' }
]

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

// Участники торгов, на которых может пожаловаться me: продавец и все, кто делал ставки, кроме себя.
// Пустой список — жаловаться нельзя (торги не закончились или me в них не участвовал).
export function complaintTargets(lot, bids, me) {
  if (!lot || !me || !TERMINAL.includes(lot.status)) return []
  const bidders = new Map()
  for (const b of bids || []) if (!bidders.has(b.userId)) bidders.set(b.userId, b.username)
  if (lot.authorId !== me && !bidders.has(me)) return []
  const out = []
  if (lot.authorId !== me) out.push({ id: lot.authorId, username: lot.authorUsername, role: 'Продавец' })
  for (const [id, username] of bidders) {
    if (id === me || id === lot.authorId) continue
    out.push({ id, username, role: id === lot.leaderId && lot.status === 'finished' ? 'Победитель' : 'Участник торгов' })
  }
  return out
}

// Типы жалоб, допустимые на target от me по этому лоту.
export function complaintTypesFor(lot, bids, me, target) {
  if (!lot || !target) return []
  const bidder = (bids || []).some((b) => b.userId === target)
  const winner = lot.status === 'finished' && lot.leaderId ? lot.leaderId : 0
  const pair = winner > 0 && ((me === lot.authorId && target === winner) || (me === winner && target === lot.authorId))
  return COMPLAINT_TYPES.filter((t) => {
    switch (t.type) {
      case 'no_contact':
        return pair
      case 'prohibited_item':
        return target === lot.authorId
      case 'suspicious_bids':
        return bidder
      default:
        return true
    }
  })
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
