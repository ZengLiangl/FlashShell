import test from 'node:test'
import assert from 'node:assert/strict'
import { buildShellRestoreTabs } from './shellSessionRestore.js'

const isPending = (id) => String(id).startsWith('__pending__')
const isLocal = (id) => id === 'local' || String(id).startsWith('local-')

test('keeps connected and previously connected tabs in display order', () => {
  const tabs = [
    { machineName: 'web1', configName: 'web1', kind: 'remote', tabLabel: 'web1', connected: true, lastCwd: '/srv/app' },
    { machineName: 'local', configName: 'local', kind: 'local', tabLabel: '本机', connected: true },
    { machineName: 'db1', configName: 'db1', kind: 'remote', tabLabel: 'db1', connected: false, everConnected: true },
  ]
  const out = buildShellRestoreTabs(tabs, ['db1', 'local', 'web1'], { isPending, isLocal })
  assert.deepEqual(out.map((t) => t.sessionId), ['db1', 'local', 'web1'])
  assert.equal(out[2].lastCwd, '/srv/app')
})

test('skips pending placeholders and never-connected tabs', () => {
  const tabs = [
    { machineName: '__pending__abc', configName: 'web1', connected: false, connecting: true },
    { machineName: 'web2', configName: 'web2', connected: false, everConnected: false },
    { machineName: 'local-2', configName: 'local-2', kind: 'local', connected: true },
  ]
  const out = buildShellRestoreTabs(tabs, tabs.map((t) => t.machineName), { isPending, isLocal })
  assert.deepEqual(out.map((t) => t.sessionId), ['local-2'])
})

test('infers kind and fills missing label/config from session id', () => {
  const tabs = [
    { machineName: 'local-3', connected: true },
    { machineName: 'web1-2', configName: 'web1', connected: true },
  ]
  const out = buildShellRestoreTabs(tabs, ['local-3', 'web1-2'], { isPending, isLocal })
  assert.equal(out[0].kind, 'local')
  assert.equal(out[0].tabLabel, 'local-3')
  assert.equal(out[1].kind, 'remote')
  assert.equal(out[1].configName, 'web1')
  assert.equal(out[1].tabLabel, 'web1-2')
})

test('dedupes order ids and ignores ids missing from tabs', () => {
  const tabs = [{ machineName: 'web1', connected: true }]
  const out = buildShellRestoreTabs(tabs, ['web1', 'web1', 'gone'], { isPending, isLocal })
  assert.deepEqual(out.map((t) => t.sessionId), ['web1'])
})

