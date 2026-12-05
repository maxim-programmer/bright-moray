// Коды восстановления доступа: подписи и файл для сохранения. Чистый модуль (без Vue).

export const RECOVERY_CODES_LOW = 3 // совпадает с model.RecoveryCodesLow: столько и меньше — пора выпустить новые

// Текст файла с кодами: пользователь сохраняет его или печатает.
export function codesFileText(username, codes, site = 'Аукционы общежития', date = new Date()) {
  const when = date.toLocaleDateString('ru-RU')
  return [
    `${site} — коды восстановления доступа`,
    `Аккаунт: ${username}`,
    `Выпущены: ${when}`,
    '',
    'Каждый код можно использовать один раз: на странице «Забыли пароль?» введите никнейм,',
    'код и новый пароль. Храните коды там, где их не увидят другие.',
    '',
    ...codes.map((c, i) => `${String(i + 1).padStart(2, ' ')}. ${c}`),
    ''
  ].join('\n')
}

// Имя файла: recovery-codes-<никнейм>.txt (без символов, недопустимых в именах файлов).
export function codesFileName(username) {
  return `recovery-codes-${String(username).replace(/[^\p{L}\p{N}_.-]/gu, '_')}.txt`
}

// Остаток кодов одной строкой и признак «пора обновить».
export function recoveryStatusView(status) {
  if (!status || !status.total) return { text: 'Кодов восстановления нет', low: true }
  const { remaining, total } = status
  if (!remaining) return { text: `Все ${total} кодов использованы`, low: true }
  return { text: `Осталось ${remaining} из ${total}`, low: remaining <= RECOVERY_CODES_LOW }
}
