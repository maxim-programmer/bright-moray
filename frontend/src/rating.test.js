import { test } from 'node:test'
import assert from 'node:assert/strict'
import { formatDelta, ratingReserve, dealView, freezeTermText } from './rating.js'

test('formatDelta: знак и настоящий минус', () => {
  assert.equal(formatDelta(2), '+2')
  assert.equal(formatDelta(-5), '−5')
  assert.equal(formatDelta(0), '0')
})

test('ratingReserve: запас до заморозки', () => {
  assert.equal(ratingReserve(10, 0), 10)
  assert.equal(ratingReserve(-1, 0), -1)
})

test('dealView: статусы и кнопка подтверждения', () => {
  assert.equal(dealView(null), null)
  assert.equal(dealView({ status: 'pending', myConfirmed: false, peerConfirmed: false }, 'Победитель').canConfirm, true)
  const waiting = dealView({ status: 'pending', myConfirmed: true, peerConfirmed: false }, 'Победитель')
  assert.equal(waiting.canConfirm, false)
  assert.match(waiting.text, /победителя/)
  assert.match(dealView({ status: 'pending', myConfirmed: false, peerConfirmed: true }, 'Продавец').text, /^Продавец/)
  assert.equal(dealView({ status: 'completed' }, 'Продавец').tone, 'good')
  assert.equal(dealView({ status: 'failed' }, 'Продавец').canConfirm, false)
})

test('freezeTermText: бессрочно и с датой', () => {
  assert.equal(freezeTermText(null), 'до решения администратора')
  assert.match(freezeTermText(Date.UTC(2026, 11, 12, 15, 0)), /^до 12 декабря/)
})
