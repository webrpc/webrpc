import { expect, test } from '@playwright/test'
import { execFile } from 'node:child_process'
import fs from 'node:fs/promises'
import os from 'node:os'
import path from 'node:path'
import { promisify } from 'node:util'
import { REPO_ROOT, freePort, startProcess, startServerOnFreePort, trackPageErrors, waitForUrl } from './helpers'

const execFileAsync = promisify(execFile)

test('webrpc-streaming: stream connects, SendMessage renders as text (not HTML)', async ({ page }) => {
  // 90s Go build + up to 2x 20s server readiness waits (with port-retry) + assertions.
  test.setTimeout(180_000)

  const exampleDir = path.join(REPO_ROOT, '_examples/webrpc-streaming')
  const webappDir = path.join(exampleDir, 'webapp')

  // Build the Go server separately with its own deadline so cold compilation
  // does not eat into the server readiness wait.
  const tmpDir = await fs.mkdtemp(path.join(os.tmpdir(), 'webrpc-streaming-smoke-'))
  const binPath = path.join(tmpDir, 'chat-server')
  let backend: Awaited<ReturnType<typeof startServerOnFreePort>> | undefined
  let vite: Awaited<ReturnType<typeof startServerOnFreePort>> | undefined

  try {
    await execFileAsync('go', ['build', '-o', binPath, '.'], {
      cwd: exampleDir,
      timeout: 90_000,
    })

    backend = await startServerOnFreePort((port) =>
      startProcess(binPath, [], {
        cwd: exampleDir,
        env: { PORT: String(port) },
      }),
    )
    vite = await startServerOnFreePort((port) =>
      startProcess('pnpm', ['exec', 'vite', '--host', '127.0.0.1', '--port', String(port), '--strictPort'], {
        cwd: webappDir,
        env: { VITE_API_URL: `http://127.0.0.1:${backend!.port}` },
      }),
    )

    const errs = await trackPageErrors(page)
    await page.goto(vite.url)

    // SubscribeMessages stream opens and logs Connected.
    await expect(page.locator('#log')).toContainText('Connected')

    // SendMessage mutation with HTML markup must render as literal text (#675).
    const payload = '<img src=x onerror=alert(1)> hello stream'
    await page.locator('#message input[name="text"]').fill(payload)
    await page.locator('#message button[type="submit"]').click()

    await expect(page.locator('#chat li')).toContainText([payload])
    await expect(page.locator('#chat img')).toHaveCount(0)

    errs.assertNone()
  } finally {
    await vite?.stop()
    await backend?.stop()
    await fs.rm(tmpDir, { recursive: true, force: true })
  }
})

// With the server down, connecting is a failed fetch, which reaches onError as a
// WebrpcRequestFailedError. The example retries it with a backoff, and connects once
// the server is up.
test('webrpc-streaming: the stream keeps reconnecting while the server is down', async ({ page }) => {
  test.setTimeout(180_000)

  const exampleDir = path.join(REPO_ROOT, '_examples/webrpc-streaming')
  const webappDir = path.join(exampleDir, 'webapp')
  const tmpDir = await fs.mkdtemp(path.join(os.tmpdir(), 'webrpc-streaming-smoke-'))
  const binPath = path.join(tmpDir, 'chat-server')
  let backend: ReturnType<typeof startProcess> | undefined
  let vite: Awaited<ReturnType<typeof startServerOnFreePort>> | undefined

  try {
    await execFileAsync('go', ['build', '-o', binPath, '.'], { cwd: exampleDir, timeout: 90_000 })
    // Nothing listens on the API port yet.
    const apiPort = await freePort()
    vite = await startServerOnFreePort((port) =>
      startProcess('pnpm', ['exec', 'vite', '--host', '127.0.0.1', '--port', String(port), '--strictPort'], {
        cwd: webappDir,
        env: { VITE_API_URL: `http://127.0.0.1:${apiPort}` },
      }),
    )

    await page.goto(vite.url)
    const log = page.locator('#log')
    // The second backoff shows that a failed attempt is retried, not only the first one.
    await expect(log).toContainText('Reconnecting in 2s', { timeout: 20_000 })
    await expect(log).not.toContainText('Connected')

    backend = startProcess(binPath, [], { cwd: exampleDir, env: { PORT: String(apiPort) } })
    await waitForUrl(`http://127.0.0.1:${apiPort}/`, backend.child, backend.stderr)
    await expect(log).toContainText('Connected', { timeout: 30_000 })
  } finally {
    await vite?.stop()
    await backend?.stop()
    await fs.rm(tmpDir, { recursive: true, force: true })
  }
})
