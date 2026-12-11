import { expect, test } from '@playwright/test'
import { once } from 'node:events'
import { REPO_ROOT, startProcess } from './helpers'

test('startProcess.stop returns promptly when the child already exited by signal', async () => {
  const proc = startProcess(process.execPath, ['-e', 'setInterval(() => {}, 1000)'], { cwd: REPO_ROOT })
  proc.child.kill('SIGKILL')
  await once(proc.child, 'exit')
  expect(proc.child.exitCode).toBeNull()
  expect(proc.child.signalCode).toBe('SIGKILL')

  // Must resolve immediately rather than hanging waiting for a second 'exit' event.
  await Promise.race([
    proc.stop(),
    new Promise((_, reject) => setTimeout(() => reject(new Error('stop() hung on signal-exited child')), 1_000)),
  ])
})
