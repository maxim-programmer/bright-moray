import { test } from 'node:test'
import assert from 'node:assert/strict'
import { codesFileText, codesFileName, recoveryStatusView } from './recovery.js'

test('codesFileText: никнейм и все коды по порядку', () => {
  const text = codesFileText('ivan', ['AAAA-BBBB-CCCC', 'DDDD-EEEE-FFFF'], 'Сайт', new Date(2026, 0, 2))
  assert.match(text, /Аккаунт: ivan/)
  assert.match(text, / 1\. AAAA-BBBB-CCCC\n 2\. DDDD-EEEE-FFFF/)
})

test('codesFileName: безопасное имя файла', () => {
  assert.equal(codesFileName('иван.p'), 'recovery-codes-иван.p.txt')
  assert.equal(codesFileName('a/b'), 'recovery-codes-a_b.txt')
})

test('recoveryStatusView: остаток и предупреждение', () => {
  assert.deepEqual(recoveryStatusView({ total: 0, remaining: 0 }), { text: 'Кодов восстановления нет', low: true })
  assert.equal(recoveryStatusView({ total: 10, remaining: 10 }).low, false)
  assert.equal(recoveryStatusView({ total: 10, remaining: 3 }).low, true)
  assert.equal(recoveryStatusView({ total: 10, remaining: 0 }).text, 'Все 10 кодов использованы')
})
