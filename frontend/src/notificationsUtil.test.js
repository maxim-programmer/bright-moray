import { test } from 'node:test'
import assert from 'node:assert/strict'
import { badgeCount, upsertNote, appendPage, markRead, noteTarget, lotIdFromPath, noteTime, noteTone } from './notificationsUtil.js'

const note = (id, updatedAt, extra = {}) => ({ id, type: 'outbid', updatedAt, read: false, ...extra })

test('badgeCount: пусто для нуля, 99+ для больших чисел', () => {
  assert.equal(badgeCount(0), '')
  assert.equal(badgeCount(undefined), '')
  assert.equal(badgeCount(7), '7')
  assert.equal(badgeCount(100), '99+')
})

test('upsertNote: новое — наверх, обновлённая группа переезжает наверх без дубля', () => {
  let list = [note(3, 300), note(2, 200), note(1, 100)]
  list = upsertNote(list, note(4, 400))
  assert.deepEqual(list.map((n) => n.id), [4, 3, 2, 1])
  list = upsertNote(list, note(1, 500, { count: 2 }))
  assert.deepEqual(list.map((n) => n.id), [1, 4, 3, 2])
  assert.equal(list[0].count, 2)
  // запоздавшее событие встаёт на своё место по времени
  list = upsertNote(list, note(5, 250))
  assert.deepEqual(list.map((n) => n.id), [1, 4, 3, 5, 2])
})

test('appendPage: без дублей', () => {
  assert.deepEqual(appendPage([note(3, 3), note(2, 2)], [note(2, 2), note(1, 1)]).map((n) => n.id), [3, 2, 1])
})

test('markRead: одно, все и все по лоту', () => {
  const list = [note(1, 1, { lotId: 5 }), note(2, 2, { lotId: 6 }), note(3, 3)]
  assert.deepEqual(markRead(list, 2).map((n) => n.read), [false, true, false])
  assert.deepEqual(markRead(list, 0, 5).map((n) => n.read), [true, false, false])
  assert.deepEqual(markRead(list, 0).map((n) => n.read), [true, true, true])
  assert.equal(markRead(list, 0)[0] === list[0], false) // новый объект — реактивность Vue
})

test('noteTarget: жалоба, лот, диалог, профиль', () => {
  assert.deepEqual(noteTarget({ complaintId: 4, lotId: 1 }), { path: '/complaints/4' })
  assert.deepEqual(noteTarget({ lotId: 1, dialogId: 2 }), { path: '/lots/1' })
  assert.deepEqual(noteTarget({ dialogId: 2 }), { dialog: 2 })
  assert.deepEqual(noteTarget({ type: 'rating_changed' }), { path: '/profile' })
  assert.equal(noteTarget({ type: 'outbid' }), null)
})

test('lotIdFromPath: только страница лота', () => {
  assert.equal(lotIdFromPath('/lots/12'), 12)
  assert.equal(lotIdFromPath('/lots/12/'), 12)
  assert.equal(lotIdFromPath('/lots/12/edit'), 0)
  assert.equal(lotIdFromPath('/lots'), 0)
})

test('noteTime и noteTone', () => {
  const now = 10 * 86_400_000
  assert.equal(noteTime(now - 5_000, now), 'только что')
  assert.equal(noteTime(now - 5 * 60_000, now), '5 мин назад')
  assert.equal(noteTime(now - 3 * 3_600_000, now), '3 ч назад')
  assert.equal(noteTone('auction_won'), 'good')
  assert.equal(noteTone('outbid'), 'bad')
  assert.equal(noteTone('auction_extended'), 'info')
})
