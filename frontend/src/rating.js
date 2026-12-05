// Рейтинг и сделки: чистые функции для оформления (проверяются rating.test.js).

// «+2», «−5» (настоящий минус), «0»
export function formatDelta(delta) {
  if (delta > 0) return '+' + delta
  if (delta < 0) return '−' + Math.abs(delta)
  return '0'
}

// Сколько ещё можно потерять до заморозки: rating − freezeBelow (заморозка — когда рейтинг ниже порога)
export function ratingReserve(rating, freezeBelow) {
  return rating - freezeBelow
}

// Состояние сделки глазами участника → { text, tone, canConfirm }
export function dealView(deal, peerRole) {
  if (!deal) return null
  const peer = peerRole === 'Победитель' ? 'победителя' : 'продавца'
  switch (deal.status) {
    case 'completed':
      return { text: 'Сделка состоялась — обе стороны получили рейтинг', tone: 'good', canConfirm: false }
    case 'failed':
      return { text: 'Сделка сорвана по решению администратора', tone: 'bad', canConfirm: false }
    case 'cancelled':
      return { text: 'Сделка отменена: итог аукциона аннулирован', tone: 'muted', canConfirm: false }
  }
  if (deal.myConfirmed && !deal.peerConfirmed) {
    return { text: `Вы подтвердили сделку. Ждём подтверждения от ${peer}`, tone: 'info', canConfirm: false }
  }
  if (!deal.myConfirmed && deal.peerConfirmed) {
    return { text: `${peerRole === 'Победитель' ? 'Победитель' : 'Продавец'} подтвердил сделку. Подтвердите и вы, если всё в порядке`, tone: 'info', canConfirm: true }
  }
  return { text: 'Встретились и передали лот? Подтвердите сделку — обеим сторонам начислится рейтинг', tone: 'info', canConfirm: true }
}

// Заморозка: «до 12 декабря, 18:00» или «до решения администратора»
export function freezeTermText(frozenUntil) {
  if (!frozenUntil) return 'до решения администратора'
  return 'до ' + new Date(frozenUntil).toLocaleString('ru-RU', { day: 'numeric', month: 'long', hour: '2-digit', minute: '2-digit' })
}

// Сроки заморозки, которые администратор выбирает из списка
export const FREEZE_TERMS = [
  { days: 1, name: '1 день' },
  { days: 3, name: '3 дня' },
  { days: 7, name: '7 дней' },
  { days: 14, name: '14 дней' },
  { days: 30, name: '30 дней' },
  { days: 90, name: '90 дней' }
]
