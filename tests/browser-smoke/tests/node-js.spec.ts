import { expect, test } from '@playwright/test'
import { once } from 'node:events'
import fs from 'node:fs/promises'
import http from 'node:http'
import type { AddressInfo } from 'node:net'
import path from 'node:path'
import { REPO_ROOT, trackPageErrors } from './helpers'

test('node-js: zero-import JS client runs in Chromium against server.mjs', async ({ page }) => {
  const exampleDir = path.join(REPO_ROOT, '_examples/node-js')
  const clientCode = await fs.readFile(path.join(exampleDir, 'client.gen.mjs'), 'utf8')

  // Import the example's own node:http server and bind it on an ephemeral port.
  const { server: apiServer } = (await import(path.join(exampleDir, 'server.mjs'))) as { server: http.Server }
  apiServer.listen(0, '127.0.0.1')
  await once(apiServer, 'listening')
  const apiPort = (apiServer.address() as AddressInfo).port

  // Tiny same-origin harness serving client.gen.mjs, an inline page, and proxying POST /rpc/* to server.mjs.
  const html = `<!doctype html>
<html>
  <body>
    <div id="status">running</div>
    <ul id="results"></ul>
    <script type="module">
      import { Example, UserNotFoundError } from '/client.gen.mjs'
      const results = document.getElementById('results')
      const add = (text) => {
        const li = document.createElement('li')
        li.textContent = text
        results.appendChild(li)
      }
      const api = new Example(window.location.origin, fetch)
      await api.ping()
      add('ping: ok')
      const { user } = await api.getUser({ userId: 1 })
      add('user: ' + user.username)
      try {
        await api.getUser({ userId: 999 })
        add('missing: unexpected success')
      } catch (err) {
        if (err instanceof UserNotFoundError) {
          add('missing: UserNotFoundError (' + err.code + ')')
        } else {
          add('missing: wrong error ' + String(err))
        }
      }
      document.getElementById('status').textContent = 'done'
    </script>
  </body>
</html>`

  const webServer = http.createServer(async (req, res) => {
    if (req.url === '/') {
      res.writeHead(200, { 'Content-Type': 'text/html; charset=utf-8' })
      res.end(html)
      return
    }
    if (req.url === '/client.gen.mjs') {
      res.writeHead(200, { 'Content-Type': 'application/javascript; charset=utf-8' })
      res.end(clientCode)
      return
    }
    if (req.method === 'POST') {
      const chunks: Buffer[] = []
      for await (const chunk of req) chunks.push(Buffer.from(chunk))
      const upstream = await fetch(`http://127.0.0.1:${apiPort}${req.url}`, {
        method: req.method,
        headers: {
          'content-type': req.headers['content-type'] ?? 'application/json',
          ...(req.headers['webrpc'] ? { webrpc: String(req.headers['webrpc']) } : {}),
        },
        body: Buffer.concat(chunks),
      })
      res.writeHead(upstream.status, Object.fromEntries(upstream.headers))
      res.end(Buffer.from(await upstream.arrayBuffer()))
      return
    }
    res.writeHead(404).end()
  })

  webServer.listen(0, '127.0.0.1')
  await once(webServer, 'listening')
  const webPort = (webServer.address() as AddressInfo).port

  try {
    // Chromium logs a console error for the intentional HTTP 404 from getUser({ userId: 999 }).
    const errs = await trackPageErrors(page, {
      ignoreConsoleError: (msg) =>
        msg.location().url.endsWith('/rpc/Example/GetUser') && msg.text().includes('404'),
    })
    await page.goto(`http://127.0.0.1:${webPort}/`)

    await expect(page.locator('#status')).toHaveText('done')
    await expect(page.locator('#results li')).toHaveText([
      'ping: ok',
      'user: alice',
      'missing: UserNotFoundError (1000)',
    ])
    errs.assertNone()
  } finally {
    webServer.close()
    apiServer.close()
  }
})
