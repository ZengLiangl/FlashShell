import test from 'node:test'
import assert from 'node:assert/strict'
import {
  createCrashReporter,
  normalizeErrorPayload,
  shouldIgnoreErrorMessage,
} from './crashReporter.js'

test('shouldIgnoreErrorMessage filters benign ResizeObserver warnings', () => {
  assert.equal(
    shouldIgnoreErrorMessage('ResizeObserver loop completed with undelivered notifications.'),
    true
  )
  assert.equal(shouldIgnoreErrorMessage('ResizeObserver loop limit exceeded'), true)
  assert.equal(shouldIgnoreErrorMessage('TypeError: cannot read x'), false)
})

test('normalizeErrorPayload handles Error, object, and string', () => {
  const err = new TypeError('boom')
  const fromErr = normalizeErrorPayload(err)
  assert.equal(fromErr.message, 'boom')
  assert.match(fromErr.stack, /TypeError: boom/)

  const fromObj = normalizeErrorPayload({ message: 'bad state', stack: 'at a.js:1' })
  assert.deepEqual(fromObj, { message: 'bad state', stack: 'at a.js:1' })

  const fromStr = normalizeErrorPayload('plain failure')
  assert.deepEqual(fromStr, { message: 'plain failure', stack: '' })
})

test('createCrashReporter deduplicates within window and caps session count', () => {
  let clock = 1000
  const calls = []
  const report = createCrashReporter({
    send: (source, message, stack) => calls.push({ source, message, stack }),
    now: () => clock,
  })

  assert.equal(report('vue', new Error('fail-1'), 'component=Pane'), true)
  assert.equal(report('vue', new Error('fail-1'), 'component=Pane'), false)
  clock += 6000
  assert.equal(report('vue', new Error('fail-1'), 'component=Pane'), true)
  assert.equal(report('window.error', 'ResizeObserver loop limit exceeded'), false)

  assert.equal(calls.length, 2)
  assert.equal(calls[0].source, 'vue')
  assert.equal(calls[0].message, 'fail-1')
  assert.match(calls[0].stack, /^component=Pane\n/)
})
