import { expect, test } from '@playwright/test'
import path from 'node:path'
import { freePort, REPO_ROOT, startProcess, trackPageErrors, waitForUrl } from './helpers'

test('webrpc-streaming: stream connects, SendMessage renders as text (not HTML)', async ({ page }) => {
  const apiPort = await freePort()
  const webPort = await freePort()
  const exampleDir = path.join(REPO_ROOT, '_examples/webrpc-streaming')
  const webappDir = path.join(exampleDir, 'webapp')

  const backend = startProcess('go', ['run', '.'], {
    cwd: exampleDir,
    env: { PORT: String(apiPort) },
  })
  const vite = startProcess('pnpm', ['exec', 'vite', '--host', '127.0.0.1', '--port', String(webPort), '--strictPort'], {
    cwd: webappDir,
    env: { VITE_API_URL: `http://127.0.0.1:${apiPort}` },
  })

  try {
    await waitForUrl(`http://127.0.0.1:${apiPort}/`, backend.child, backend.stderr)
    const webUrl = `http://127.0.0.1:${webPort}/`
    await waitForUrl(webUrl, vite.child, vite.stderr)

    const errs = await trackPageErrors(page)
    await page.goto(webUrl)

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
    await vite.stop()
    await backend.stop()
  }
})
