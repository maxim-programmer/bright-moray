// Чистые функции уведомлений (без Vue и сети) — их проверяют тесты notificationsUtil.test.js.

// Сколько показывать на значке: 1…99, дальше «99+»
export function badgeCount(n) {
  if (!n || n < 1) return ''
  return n > 99 ? '99+' : String(n)
}

// Новое или обновлённое (сгруппированное) уведомление: заменяет старую версию и встаёт наверх.
// Список отсортирован по updatedAt (свежие сверху), как его отдаёт сервер.
export function upsertNote(list, note) {
  const rest = list.filter((n) => n.id !== note.id)
  const i = rest.findIndex((n) => (n.updatedAt || 0) < (note.updatedAt || 0))
  if (i === -1) return [...rest, note]
  return [...rest.slice(0, i), note, ...rest.slice(i)]
}

// Дописывает следующую страницу без дублей (пока листали, сверху могли прийти новые)
export function appendPage(list, page) {
  const seen = new Set(list.map((n) => n.id))
  return [...list, ...page.filter((n) => !seen.has(n.id))]
}

// Отметка «прочитано»: id — одно уведомление; id = 0 — все (lotId задан — все по этому лоту)
export function markRead(list, id, lotId = 0) {
  return list.map((n) => {
    const hit = id ? n.id === id : !lotId || n.lotId === lotId
    return hit && !n.read ? { ...n, read: true } : n
  })
}

// Типы, которые относятся к профилю пользователя (рейтинг, заморозка): ведут в профиль
const PROFILE_TYPES = new Set(['rating_changed', 'account_frozen', 'account_unfrozen'])

// Куда ведёт уведомление: { complaint }, { lot }, { dialog }, { path } или null.
// Жалоба важнее лота (решение по жалобе смотрят на её странице), лот — важнее диалога.
export function noteTarget(note) {
  if (note.complaintId) return { path: '/complaints/' + note.complaintId }
  if (note.lotId) return { path: '/lots/' + note.lotId }
  if (note.dialogId) return { dialog: note.dialogId }
  if (PROFILE_TYPES.has(note.type)) return { path: '/profile' }
  return null
}

// id лота, страница которого открыта (path вида /lots/12), иначе 0
export function lotIdFromPath(path) {
  const m = /^\/lots\/(\d+)\/?$/.exec(path || '')
  return m ? Number(m[1]) : 0
}

// «Только что», «5 мин назад», «3 ч назад», иначе дата
export function noteTime(ts, now = Date.now()) {
  const diff = Math.max(0, now - ts)
  if (diff < 60_000) return 'только что'
  if (diff < 3_600_000) return Math.floor(diff / 60_000) + ' мин назад'
  if (diff < 86_400_000) return Math.floor(diff / 3_600_000) + ' ч назад'
  return new Date(ts).toLocaleDateString('ru-RU', { day: 'numeric', month: 'long' })
}

// Иконка-тип для оформления: good / bad / info
export function noteTone(type) {
  switch (type) {
    case 'auction_won':
    case 'lot_sold':
    case 'lot_approved':
    case 'deal_confirmed':
    case 'account_unfrozen':
      return 'good'
    case 'outbid':
    case 'lot_rejected':
    case 'account_frozen':
      return 'bad'
    default:
      return 'info'
  }
}
