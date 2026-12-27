import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  categoryUnavailable, checkDescription, complaintOutcome, complaintTarget, complaintTitle, typesFor
} from './complaints.js'

const lot = { status: 'finished', authorId: 1, authorUsername: 'seller', leaderId: 2 }
const bids = [
  { userId: 2, username: 'winner' },
  { userId: 3, username: 'loser' },
  { userId: 2, username: 'winner' }
]

test('complaintTarget: только участники и только после торгов', () => {
  assert.equal(complaintTarget({ ...lot, status: 'active' }, bids, 1), null)
  assert.equal(complaintTarget(lot, bids, 99), null) // не участвовал
  assert.equal(complaintTarget(lot, [], 1), null) // ставок не было — жаловаться не на кого
  assert.deepEqual(complaintTarget(lot, bids, 1), { id: 2, username: 'winner' })
  assert.deepEqual(complaintTarget(lot, bids, 3), { id: 1, username: 'seller' })
})

test('typesFor: у аукциона причины зависят от лота', () => {
  assert.deepEqual(typesFor('auction', { types: ['prohibited_item', 'other'] }).map((t) => t.type), ['prohibited_item', 'other'])
  assert.deepEqual(typesFor('auction', undefined), [])
  assert.equal(typesFor('profile').length, 3)
  assert.deepEqual(typesFor(''), [])
})

test('categoryUnavailable: объясняет, почему нельзя', () => {
  const options = { hasChat: false, lots: [], open: ['profile'] }
  assert.match(categoryUnavailable('chat', options), /нет переписки/)
  assert.match(categoryUnavailable('auction', options), /Нет завершённых торгов/)
  assert.match(categoryUnavailable('profile', options), /на рассмотрении/)
  assert.equal(categoryUnavailable('other', options), '')
  assert.equal(categoryUnavailable('chat', { ...options, hasChat: true }), '')
})

test('complaintTitle: категория и причина', () => {
  assert.equal(complaintTitle('auction', 'no_contact'), 'Аукцион: не вышел на связь')
  assert.equal(complaintTitle('chat', 'other'), 'Общение в чате')
})

test('checkDescription и complaintOutcome', () => {
  assert.notEqual(checkDescription('коротко'), '')
  assert.equal(checkDescription('  Не отвечает уже неделю  '), '')
  assert.equal(complaintOutcome({ status: 'open' }, String), '')
  assert.equal(complaintOutcome({ status: 'rejected' }, String), 'Жалоба отклонена')
  assert.equal(complaintOutcome({ status: 'accepted', ratingDelta: -3, sanction: 'block' }, String),
    'Жалоба принята: рейтинг −3, блокировка аккаунта')
})
