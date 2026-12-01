// Параметры аукциона, которые задаёт автор лота: шаг ставки, длительность и антиснайп
// (окно — за сколько до конца ставка продлевает аукцион, продление — на сколько).
//
// Правила и тексты ошибок повторяют бэкенд (backend/model/auction.go) и ограничения БД
// (миграция 008): при изменении границ меняйте все три места. Чистые функции — проверяются
// тестами (auctionParams.test.js).

export const STEP = { min: 1, max: 100_000_000, def: 1 } // ₽
export const DURATION = { min: 60, max: 30 * 86400, def: 86400 } // секунды: 1 минута … 30 суток, по умолчанию сутки
export const ANTI_SNIPE = { min: 1, max: 86400, def: 120 } // секунды: и окно, и продление

// Единицы полей ввода длительности и их вес в секундах
export const UNIT_SECONDS = { d: 86400, h: 3600, m: 60, s: 1 }
export const UNIT_LABELS = { d: 'сут', h: 'ч', m: 'мин', s: 'сек' }
export const DURATION_UNITS = ['d', 'h', 'm'] // длительность аукциона: сутки, часы, минуты
export const ANTI_SNIPE_UNITS = ['h', 'm', 's'] // окно и продление: часы, минуты, секунды

// 100000000 → «100 000 000» (неразрывные пробелы, как на бэкенде)
function spaced(n) {
  return String(n).replace(/\B(?=(\d{3})+(?!\d))/g, '\u00a0')
}

// Секунды → «1 д 2 ч 3 мин 4 с», ноль → «0 с»
export function formatDuration(sec) {
  if (!Number.isFinite(sec) || sec <= 0) return '0 с'
  let rest = Math.floor(sec)
  const out = []
  for (const [size, name] of [[86400, 'д'], [3600, 'ч'], [60, 'мин'], [1, 'с']]) {
    const n = Math.floor(rest / size)
    if (n > 0) out.push(`${n} ${name}`)
    rest -= n * size
  }
  return out.join(' ')
}

// Значения полей ввода (строки по единицам) → секунды.
// null — все поля пусты (параметр не задан); NaN — в каком-то поле не целое неотрицательное число.
export function partsToSeconds(parts) {
  let total = 0
  let any = false
  for (const [unit, raw] of Object.entries(parts)) {
    const text = String(raw ?? '').trim()
    if (text === '') continue
    any = true
    if (!/^\d{1,9}$/.test(text)) return NaN
    total += Number(text) * UNIT_SECONDS[unit]
  }
  return any ? total : null
}

// Секунды → значения полей по перечисленным единицам (старшие единицы забирают своё, остаток — младшим).
// null → пустые поля.
export function secondsToParts(total, units) {
  const out = {}
  let rest = total == null || !Number.isFinite(total) ? null : Math.floor(total)
  for (const unit of units) {
    if (rest == null) {
      out[unit] = ''
      continue
    }
    const n = Math.floor(rest / UNIT_SECONDS[unit])
    out[unit] = String(n)
    rest -= n * UNIT_SECONDS[unit]
  }
  return out
}

// Проверка итоговых параметров; возвращает текст ошибки или ''. Порядок и тексты — как в Go.
export function validateParams(p) {
  const { step, durationSec, antiSnipeWindowSec: window, antiSnipeExtendSec: extend } = p
  if (!Number.isInteger(step) || step < STEP.min || step > STEP.max) {
    return `Минимальный шаг ставки: от ${spaced(STEP.min)} до ${spaced(STEP.max)} ₽`
  }
  if (!Number.isInteger(durationSec) || durationSec < DURATION.min || durationSec > DURATION.max) {
    return `Длительность: от ${formatDuration(DURATION.min)} до ${formatDuration(DURATION.max)}`
  }
  if (!Number.isInteger(window) || window < 0 || window > ANTI_SNIPE.max) {
    return `«Ставка в последние»: от ${formatDuration(ANTI_SNIPE.min)} до ${formatDuration(ANTI_SNIPE.max)}`
  }
  if (!Number.isInteger(extend) || extend < 0 || extend > ANTI_SNIPE.max) {
    return `«Продлить на»: от ${formatDuration(ANTI_SNIPE.min)} до ${formatDuration(ANTI_SNIPE.max)}`
  }
  if ((window === 0) !== (extend === 0)) return 'Заполните оба поля продления или отметьте «Не продлевать аукцион»'
  if (window > durationSec) {
    return `«Ставка в последние» (${formatDuration(window)}) не может быть больше длительности аукциона (${formatDuration(durationSec)})`
  }
  return ''
}

// Подставляет значения по умолчанию вместо незаполненных полей и проверяет результат —
// ровно так же, как это делает бэкенд (AuctionInput.Resolve).
//
// Вход: step — строка из <input> ('' — не задан); durationSec, windowSec, extendSec — секунды,
// null (не задано) или NaN (некорректный ввод); antiSnipeOff — продление отключено галочкой.
// Выход: { params, error } — params всегда заполнен (для предпросмотра), error — текст или ''.
export function resolveParams({ step = '', durationSec = null, windowSec = null, extendSec = null, antiSnipeOff = false }) {
  const stepText = String(step ?? '').trim()
  const stepValue = stepText === '' ? STEP.def : /^\d{1,12}$/.test(stepText) ? Number(stepText) : NaN
  const duration = durationSec ?? DURATION.def
  let window
  let extend
  if (antiSnipeOff) {
    window = 0
    extend = 0
  } else {
    window = windowSec
    extend = extendSec
    // окно по умолчанию не больше длительности: иначе у короткого аукциона оно само нарушало бы правило
    const defWindow = duration > 0 && ANTI_SNIPE.def > duration ? duration : ANTI_SNIPE.def
    if (window == null && extend === 0) window = 0
    if (extend == null && window === 0) extend = 0
    if (window == null) window = defWindow
    if (extend == null) extend = ANTI_SNIPE.def
  }
  const params = { step: stepValue, durationSec: duration, antiSnipeWindowSec: window, antiSnipeExtendSec: extend }
  return { params, error: validateParams(params) }
}
