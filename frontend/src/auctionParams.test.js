import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  ANTI_SNIPE,
  DURATION,
  STEP,
  formatDuration,
  partsToSeconds,
  resolveParams,
  secondsToParts,
  validateParams
} from './auctionParams.js'

test('formatDuration', () => {
  assert.equal(formatDuration(0), '0 с')
  assert.equal(formatDuration(60), '1 мин')
  assert.equal(formatDuration(90), '1 мин 30 с')
  assert.equal(formatDuration(90061), '1 д 1 ч 1 мин 1 с')
  assert.equal(formatDuration(30 * 86400), '30 д')
})

test('partsToSeconds: пусто, число, мусор', () => {
  assert.equal(partsToSeconds({ d: '', h: '', m: '' }), null)
  assert.equal(partsToSeconds({ d: '1', h: '2', m: '' }), 86400 + 7200)
  assert.equal(partsToSeconds({ d: '0', h: '0', m: '0' }), 0)
  assert.ok(Number.isNaN(partsToSeconds({ d: '1.5', h: '', m: '' })))
  assert.ok(Number.isNaN(partsToSeconds({ d: '-1', h: '', m: '' })))
  assert.ok(Number.isNaN(partsToSeconds({ d: '1e3', h: '', m: '' })))
  assert.ok(Number.isNaN(partsToSeconds({ d: '9999999999', h: '', m: '' })))
})

test('secondsToParts: старшие единицы забирают своё', () => {
  assert.deepEqual(secondsToParts(90000, ['d', 'h', 'm']), { d: '1', h: '1', m: '0' })
  assert.deepEqual(secondsToParts(30 * 86400, ['h', 'm', 's']), { h: '720', m: '0', s: '0' })
  assert.deepEqual(secondsToParts(125, ['h', 'm', 's']), { h: '0', m: '2', s: '5' })
  assert.deepEqual(secondsToParts(null, ['d', 'h', 'm']), { d: '', h: '', m: '' })
})

test('partsToSeconds и secondsToParts обратимы', () => {
  for (const sec of [1, 59, 60, 3599, 86399, 86400 * 30 + 3661]) {
    assert.equal(partsToSeconds(secondsToParts(sec, ['d', 'h', 'm', 's'])), sec)
  }
})

test('resolveParams: значения по умолчанию', () => {
  const { params, error } = resolveParams({})
  assert.equal(error, '')
  assert.deepEqual(params, { step: 1, durationSec: 86400, antiSnipeWindowSec: 120, antiSnipeExtendSec: 120 })
})

test('resolveParams: короткий аукцион — окно по умолчанию обрезается до длительности', () => {
  const { params, error } = resolveParams({ durationSec: 60 })
  assert.equal(error, '')
  assert.equal(params.antiSnipeWindowSec, 60)
  assert.equal(params.antiSnipeExtendSec, 120)
})

test('resolveParams: окно длиннее аукциона — ошибка (пример из задачи: окно 30 мин, аукцион 15 мин)', () => {
  const { error } = resolveParams({ durationSec: 15 * 60, windowSec: 30 * 60, extendSec: 60 })
  assert.match(error, /«Ставка в последние» \(30 мин\) не может быть больше длительности аукциона \(15 мин\)/)
})

test('resolveParams: окно равно длительности — можно, на секунду больше — нельзя', () => {
  assert.equal(resolveParams({ durationSec: 900, windowSec: 900, extendSec: 60 }).error, '')
  assert.notEqual(resolveParams({ durationSec: 900, windowSec: 901, extendSec: 60 }).error, '')
})

test('resolveParams: отключение продления', () => {
  const off = resolveParams({ antiSnipeOff: true, windowSec: 99999, extendSec: 1 })
  assert.equal(off.error, '')
  assert.equal(off.params.antiSnipeWindowSec, 0)
  assert.equal(off.params.antiSnipeExtendSec, 0)
  // явный 0 в одном поле при пустом втором тоже выключает продление (как на бэкенде)
  assert.equal(resolveParams({ windowSec: 0 }).params.antiSnipeExtendSec, 0)
  assert.equal(resolveParams({ extendSec: 0 }).params.antiSnipeWindowSec, 0)
  // а ноль при положительном втором — ошибка
  assert.match(resolveParams({ windowSec: 0, extendSec: 60 }).error, /Заполните оба поля/)
  assert.match(resolveParams({ windowSec: 60, extendSec: 0 }).error, /Заполните оба поля/)
})

test('resolveParams: шаг', () => {
  assert.equal(resolveParams({ step: '25' }).params.step, 25)
  for (const bad of ['0', '-1', '1.5', '1e3', 'abc', String(STEP.max + 1)]) {
    assert.match(resolveParams({ step: bad }).error, /Минимальный шаг ставки/, bad)
  }
  assert.equal(resolveParams({ step: String(STEP.max) }).error, '')
})

test('resolveParams: границы длительности и продления', () => {
  assert.equal(resolveParams({ durationSec: DURATION.min }).error, '')
  assert.equal(resolveParams({ durationSec: DURATION.max }).error, '')
  assert.match(resolveParams({ durationSec: DURATION.min - 1 }).error, /Длительность/)
  assert.match(resolveParams({ durationSec: DURATION.max + 1 }).error, /Длительность/)
  assert.match(resolveParams({ durationSec: 0 }).error, /Длительность/)
  assert.match(resolveParams({ durationSec: NaN }).error, /Длительность/)
  assert.match(resolveParams({ durationSec: DURATION.max, windowSec: ANTI_SNIPE.max + 1, extendSec: 60 }).error, /Ставка в последние/)
  assert.match(resolveParams({ extendSec: ANTI_SNIPE.max + 1 }).error, /Продлить на/)
  assert.match(resolveParams({ windowSec: NaN, extendSec: 60 }).error, /Ставка в последние/)
})

test('validateParams: полный набор', () => {
  assert.equal(validateParams({ step: 1, durationSec: 60, antiSnipeWindowSec: 0, antiSnipeExtendSec: 0 }), '')
  assert.match(validateParams({ step: 1, durationSec: 60, antiSnipeWindowSec: 61, antiSnipeExtendSec: 1 }), /не может быть больше/)
})
