import test from 'node:test'
import assert from 'node:assert/strict'
import {
  createCrashReporter,
  filterErrorStack,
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

test('createCrashReporter allows the next interval when errors repeat exactly every five seconds', () => {
  let clock = 0
  const calls = []
  const report = createCrashReporter({
    send: (source, message) => calls.push({ source, message, clock }),
    now: () => clock,
  })

  for (let i = 0; i < 6; i++) {
    report('window.error', 'repeated failure')
    clock += 5000
  }

  assert.deepEqual(calls.map((c) => c.clock), [0, 5000, 10000, 15000, 20000, 25000])
})

test('createCrashReporter keeps window location and filters framework internals', () => {
  const calls = []
  const report = createCrashReporter({
    send: (source, message, stack) => calls.push({ source, message, stack }),
  })
  const stack = [
    'TypeError: render failed',
    'at renderList@wails://wails.localhost:34115/node_modules/.vite/deps/chunk-ABC.js:5475:26',
    'at App@wails://wails.localhost:34115/src/views/App.vue:42:10',
    'at flushJobs@wails://wails.localhost:34115/node_modules/.vite/deps/chunk-ABC.js:2601:30',
    'at Callback@wails://wails.localhost:34115/wails/runtime.js:243:22',
  ].join('\n')

  assert.equal(report('vue:render function', { message: 'render failed', stack }, 'component=MachineConnectList'), true)
  const out = calls[0].stack
  assert.match(out, /^component=MachineConnectList\nTypeError: render failed/)
  assert.match(out, /src\/views\/App\.vue:42:10/)
  assert.match(out, /\[framework stack omitted\] \(3 frames\)/)
  assert.doesNotMatch(out, /node_modules\/\.vite/)
  assert.doesNotMatch(out, /\/wails\/runtime\.js/)
})

test('filterErrorStack limits retained frames without hiding all diagnostics', () => {
  const stack = Array.from({ length: 30 }, (_, i) => `at appFrame${i}@wails://wails/assets/App.js:${i + 1}:1`).join('\n')
  const out = filterErrorStack(stack)
  assert.equal(out.split('\n').filter((line) => line.startsWith('at appFrame')).length, 24)
  assert.match(out, /\[additional stack omitted\]/)
  assert.equal(filterErrorStack(''), '')
})

test('createCrashReporter rolls back count and dedup state after synchronous send failure', () => {
  let clock = 1000
  let fail = true
  const calls = []
  const report = createCrashReporter({
    send: () => {
      if (fail) throw new Error('bridge unavailable')
      calls.push(clock)
    },
    now: () => clock,
  })

  assert.equal(report('window.error', 'retry me'), false)
  fail = false
  assert.equal(report('window.error', 'retry me'), true)
  assert.deepEqual(calls, [1000])
})
