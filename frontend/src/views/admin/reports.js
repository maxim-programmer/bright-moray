// Подписи для жалоб на чат (раздел «Жалобы» в админ-панели).

export const REPORT_STATUSES = [
  { id: 'open', name: 'Нерассмотренные' },
  { id: 'resolved', name: 'Подтверждённые' },
  { id: 'dismissed', name: 'Отклонённые' },
  { id: '', name: 'Все' }
]

const STATUS_TEXT = {
  open: 'Ждёт рассмотрения',
  resolved: 'Нарушение подтверждено',
  dismissed: 'Отклонена'
}

const STATUS_CLASS = {
  open: 'pending',
  resolved: 'cancelled',
  dismissed: 'neutral'
}

export function reportStatusText(status) {
  return STATUS_TEXT[status] || status
}

export function reportStatusClass(status) {
  return STATUS_CLASS[status] || 'neutral'
}
