import test from 'node:test'
import assert from 'node:assert/strict'
import {
  localCrumbs,
  localJoin,
  localParent,
  localBasename,
  remoteCrumbs,
  remoteJoin,
  remoteParent,
  remoteBasename,
  modeStringToOctal,
  octalToModeBits,
  fileKindLabel,
} from './fileManager.js'

test('本地路径：POSIX', () => {
  assert.equal(localJoin('/Users/a', 'b.txt'), '/Users/a/b.txt')
  assert.equal(localJoin('/', 'tmp'), '/tmp')
  assert.equal(localParent('/Users/a'), '/Users')
  assert.equal(localParent('/Users'), '/')
  assert.equal(localBasename('/Users/a/'), 'a')
  assert.deepEqual(localCrumbs('/Users/a').map((c) => c.path), ['/', '/Users', '/Users/a'])
})

test('本地路径：Windows', () => {
  assert.equal(localJoin('C:\\', 'Users'), 'C:\\Users')
  assert.equal(localJoin('C:\\Users', 'a'), 'C:\\Users\\a')
  assert.equal(localParent('C:\\Users'), 'C:\\')
  assert.equal(localParent('C:\\'), 'C:\\')
  assert.deepEqual(localCrumbs('C:\\Users\\a').map((c) => c.path), ['C:\\', 'C:\\Users', 'C:\\Users\\a'])
})

test('远端路径', () => {
  assert.equal(remoteJoin('/', 'etc'), '/etc')
  assert.equal(remoteJoin('/var/', 'log'), '/var/log')
  assert.equal(remoteParent('/var/log'), '/var')
  assert.equal(remoteParent('/var'), '/')
  assert.equal(remoteBasename('/var/log'), 'log')
  assert.deepEqual(remoteCrumbs('/var/log').map((c) => c.label), ['/', 'var', 'log'])
})

test('权限换算', () => {
  assert.equal(modeStringToOctal('drwxr-xr-x'), 0o755)
  assert.equal(modeStringToOctal('-rw-r--r--'), 0o644)
  assert.equal(modeStringToOctal(''), null)
  assert.equal(octalToModeBits(0o750), 'rwxr-x---')
})

test('类型文案', () => {
  assert.equal(fileKindLabel({ isDir: true, name: 'a' }), '文件夹')
  assert.equal(fileKindLabel({ name: 'a.json' }), 'JSON')
  assert.equal(fileKindLabel({ name: 'Makefile' }), '文稿')
})
