import { test } from 'node:test'
import assert from 'node:assert/strict'
import { complaintTargets, complaintTypesFor, checkDescription, complaintOutcome } from './complaints.js'

const lot = { status: 'finished', authorId: 1, authorUsername: 'seller', leaderId: 2 }
const bids = [
  { userId: 2, username: 'winner' },
  { userId: 3, username: 'loser' },
  { userId: 2, username: 'winner' }
]
const types = (me, target, l = lot) => complaintTypesFor(l, bids, me, target).map((t) => t.type)

test('complaintTargets: только участники и только после торгов', () => {
  assert.deepEqual(complaintTargets({ ...lot, status: 'active' }, bids, 1), [])
  assert.deepEqual(complaintTargets(lot, bids, 99), []) // не участвовал
  assert.deepEqual(complaintTargets(lot, bids, 1).map((t) => t.id), [2, 3])
  const fromLoser = complaintTargets(lot, bids, 3)
  assert.deepEqual(fromLoser.map((t) => [t.id, t.role]), [[1, 'Продавец'], [2, 'Победитель']])
})

test('complaintTypesFor: «не вышел на связь» — только продавец ↔ победитель', () => {
  assert.deepEqual(types(1, 2), ['no_contact', 'suspicious_bids', 'other'])
  assert.deepEqual(types(2, 1), ['no_contact', 'prohibited_item', 'other'])
  assert.deepEqual(types(3, 1), ['prohibited_item', 'other'])
  assert.deepEqual(types(1, 3), ['suspicious_bids', 'other'])
  assert.deepEqual(types(1, 2, { ...lot, status: 'cancelled' }), ['suspicious_bids', 'other'])
})

test('checkDescription и complaintOutcome', () => {
  assert.notEqual(checkDescription('коротко'), '')
  assert.equal(checkDescription('  Не отвечает уже неделю  '), '')
  assert.equal(complaintOutcome({ status: 'open' }, String), '')
  assert.equal(complaintOutcome({ status: 'rejected' }, String), 'Жалоба отклонена')
  assert.equal(complaintOutcome({ status: 'accepted', ratingDelta: -3, sanction: 'block' }, String),
    'Жалоба принята: рейтинг −3, блокировка аккаунта')
})
