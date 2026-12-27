import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  charCount,
  normalizeBody,
  validateBody,
  mergeMessages,
  mergeLatestPage,
  upsertDialog,
  withMessage,
  isSystem,
  isReadByPeer,
  composeBlockReason,
  chatErrorText,
  previewText,
  badgeText,
  auctionDraft,
  MAX_MESSAGE_LENGTH
} from './chatUtil.js'

const msg = (id, extra = {}) => ({ id, dialogId: 1, senderId: 7, kind: 'text', body: 'm' + id, createdAt: id * 1000, ...extra })

test('длина считается в символах, а не в UTF-16', () => {
  assert.equal(charCount('😀😀'), 2)
  assert.equal(charCount(''), 0)
})

test('normalizeBody: убирает управляющие символы и пробелы по краям, оставляет переводы строк', () => {
  assert.equal(normalizeBody('  при\u0007вет\r\nмир\t '), 'привет\nмир')
})

test('validateBody: пустое и слишком длинное сообщение', () => {
  assert.equal(validateBody('   \n '), 'Сообщение не может быть пустым')
  assert.equal(validateBody('a'.repeat(MAX_MESSAGE_LENGTH)), '')
  assert.match(validateBody('a'.repeat(MAX_MESSAGE_LENGTH + 1)), /не длиннее/)
  assert.equal(validateBody('😀'.repeat(MAX_MESSAGE_LENGTH)), '') // эмодзи — по одному символу
})

test('mergeMessages: без дублей и по возрастанию id', () => {
  const merged = mergeMessages([msg(3), msg(1)], [msg(2), msg(3, { body: 'new' })])
  assert.deepEqual(merged.map((m) => m.id), [1, 2, 3])
  assert.equal(merged[2].body, 'new')
})

test('mergeLatestPage: склеивает, если пропуска нет', () => {
  const res = mergeLatestPage([msg(1), msg(2)], { messages: [msg(2), msg(3)], hasMore: true })
  assert.deepEqual(res.messages.map((m) => m.id), [1, 2, 3])
  assert.equal(res.hasMore, null)
})

test('mergeLatestPage: при возможном пропуске показывает только свежую страницу', () => {
  const res = mergeLatestPage([msg(1), msg(2)], { messages: [msg(10), msg(11)], hasMore: true })
  assert.deepEqual(res.messages.map((m) => m.id), [10, 11])
  assert.equal(res.hasMore, true)
})

test('mergeLatestPage: полная история без hasMore склеивается', () => {
  const res = mergeLatestPage([msg(1)], { messages: [msg(5)], hasMore: false })
  assert.deepEqual(res.messages.map((m) => m.id), [1, 5])
})

test('upsertDialog: свежие сверху, пустой диалог в список не попадает', () => {
  const a = { id: 1, updatedAt: 100, lastMessage: msg(1) }
  const b = { id: 2, updatedAt: 200, lastMessage: msg(2) }
  let list = upsertDialog([], a)
  list = upsertDialog(list, b)
  assert.deepEqual(list.map((d) => d.id), [2, 1])
  list = upsertDialog(list, { ...a, updatedAt: 300 })
  assert.deepEqual(list.map((d) => d.id), [1, 2])
  assert.deepEqual(upsertDialog(list, { id: 3, updatedAt: 400, lastMessage: null }).map((d) => d.id), [1, 2])
})

test('withMessage: последнее сообщение не откатывается назад', () => {
  const d = { id: 1, updatedAt: 5000, lastMessage: msg(5) }
  assert.equal(withMessage(d, msg(4)), d)
  const next = withMessage(d, msg(6))
  assert.equal(next.lastMessage.id, 6)
  assert.equal(next.updatedAt, 6000)
})

test('системные сообщения и «прочитано»', () => {
  assert.equal(isSystem(msg(1, { kind: 'system', senderId: null })), true)
  assert.equal(isSystem(msg(1)), false)
  assert.equal(isReadByPeer(msg(5), { peerReadId: 5 }), true)
  assert.equal(isReadByPeer(msg(6), { peerReadId: 5 }), false)
})

test('composeBlockReason: блокировки и заморозка запрещают писать', () => {
  assert.equal(composeBlockReason({ blockedByMe: false, blockedMe: false }, { frozen: false }), '')
  assert.match(composeBlockReason({ blockedByMe: true }, {}), /заблокировали/)
  assert.match(composeBlockReason({ blockedMe: true }, {}), /ограничил/)
  assert.match(composeBlockReason({}, { frozen: true }), /заморожен/)
})

test('chatErrorText: текст сервера, а для сетевых ошибок — свой', () => {
  assert.equal(chatErrorText('rate_limited', 'Слишком много сообщений. Подождите немного'), 'Слишком много сообщений. Подождите немного')
  assert.match(chatErrorText('timeout', 'Сервер не ответил'), /проверьте переписку/)
  assert.equal(chatErrorText('weird', ''), 'Ошибка сервера')
})

test('previewText и badgeText', () => {
  assert.equal(previewText({ lastMessage: msg(1, { senderId: 3, body: 'привет\nсосед' }) }, 3), 'Вы: привет сосед')
  assert.equal(previewText({ lastMessage: msg(1, { kind: 'system', senderId: null, body: 'Итог' }) }, 3), 'Итог')
  assert.equal(previewText({ lastMessage: null }, 3), 'Нет сообщений')
  assert.equal(badgeText(0), '')
  assert.equal(badgeText(5), '5')
  assert.equal(badgeText(150), '99+')
})

test('auctionDraft: свой текст для продавца и победителя, с самым длинным названием помещается в сообщение', () => {
  assert.match(auctionDraft('Победитель', 'Лампа', '500 ₽'), /Вы победили в аукционе «Лампа», итоговая цена 500 ₽/)
  assert.match(auctionDraft('Продавец', 'Лампа', '500 ₽'), /Я победитель аукциона «Лампа»/)
  assert.equal(validateBody(auctionDraft('Продавец', 'а'.repeat(255), '1 000 000 000 ₽')), '')
})
