import { test } from 'node:test'
import assert from 'node:assert/strict'
import { eventDetails, describeEvent, duration } from './format.js'

const names = { category: (id) => ({ tech: 'Техника', books: 'Книги' })[id] || id, subcategory: (id) => id }

// В подробностях не должно быть следов JSON: фигурных скобок, кавычек-ключей, [object Object]
function assertReadable(lines) {
  for (const line of lines) {
    assert.doesNotMatch(line, /[{}\[\]]|"\w+":|object Object|undefined|NaN/, line)
  }
}

test('duration: секунды словами', () => {
  assert.equal(duration(30), '30 с')
  assert.equal(duration(90 * 60), '1 ч 30 мин')
  assert.equal(duration(2 * 86400 + 3 * 3600), '2 д 3 ч')
})

test('lot.updated: каждое изменение отдельной строкой, категории по названию', () => {
  const lines = eventDetails(
    {
      type: 'lot.updated',
      details: {
        title: 'Чайник',
        changes: {
          title: { from: 'Чайник', to: 'Чайник Bosch' },
          description: { from: 'старое', to: 'новое' },
          category: { from: 'books', to: 'tech' },
          startPrice: { from: 500, to: 700 },
          durationSec: { from: 86400, to: 172800 },
          antiSnipeWindowSec: { from: 0, to: 300 },
          images: { total: 4, added: 2, removed: 1 }
        },
        previousStatus: 'rejected',
        status: 'pending',
        byAuthor: true
      }
    },
    names
  )
  assert.deepEqual(lines, [
    '«Чайник»',
    'Название: «Чайник» → «Чайник Bosch»',
    'Описание изменено',
    'Категория: Книги → Техника',
    'Стартовая цена: 500 ₽ → 700 ₽',
    'Длительность: 1 д → 2 д',
    'Окно продления: выключено → 5 мин',
    'Фото: добавлено 2, удалено 1, всего 4',
    'Лот вернулся на модерацию'
  ])
})

test('settings.updated: настройки по-русски', () => {
  const lines = eventDetails({
    type: 'settings.updated',
    details: { changes: { moderationLotsPerHour: { from: 0, to: 5 }, ratingDealReward: { from: 1, to: 2 } } }
  })
  assert.deepEqual(lines, ['Порог модерации, лотов за час: выключено → 5', 'Начисление за сделку: 1 → 2'])
})

test('события без своей подписи раньше выводились JSON-ом', () => {
  const cases = [
    { type: 'user.rating_changed', details: { delta: -5, from: 10, to: 5, kind: 'complaint', reason: 'Жалоба №3' } },
    { type: 'user.frozen', details: { reason: 'Рейтинг ниже порога', auto: true, rating: -1, threshold: 0 } },
    { type: 'user.freeze_term', details: { until: null } },
    { type: 'user.unfrozen', details: { expired: true } },
    { type: 'user.password_reset', details: { ip: '10.0.0.1', remainingCodes: 9, sessionsRevoked: 2 } },
    { type: 'deal.completed', details: { title: 'Лампа', sellerId: 1, buyerId: 2, price: 300, auto: true } },
    { type: 'complaint.resolved', details: { complaintId: 7, type: 'no_contact', decision: 'accepted', comment: 'Подтверждено', ratingDelta: -3, sanction: 'freeze' } },
    { type: 'some.future_event', details: { nested: { a: 1 }, list: [1, 2] } }
  ]
  for (const e of cases) assertReadable(eventDetails(e))
  assert.deepEqual(eventDetails(cases[0]), ['Рейтинг 10 → 5 (−5)', 'Причина: Жалоба №3'])
  assert.deepEqual(eventDetails(cases[2]), ['Новый срок: бессрочно, до решения администратора'])
  assert.deepEqual(eventDetails(cases[6]), ['Жалоба №7', 'Аукцион: не вышел на связь — принята', 'Рейтинг −3', 'Санкция: заморозка', 'Комментарий: Подтверждено'])
  assert.deepEqual(eventDetails(cases[7]), [])
})

test('describeEvent: строки через точку', () => {
  assert.equal(describeEvent({ type: 'bid.placed', details: { amount: 900, extended: true } }), 'Ставка 900 ₽ · Аукцион продлён')
})
