import { expect, type ConsoleMessage, type Page } from '@playwright/test'
import { spawn, type ChildProcess } from 'node:child_process'
import { once } from 'node:events'
import net from 'node:net'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

export const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../..')

export const freePort = async (): Promise<number> => {
  const srv = net.createServer()
  srv.listen(0, '127.0.0.1')
  await once(srv, 'listening')
  const { port } = srv.address() as net.AddressInfo
  srv.close()
  await once(srv, 'close')
  return port
}

export const waitForUrl = async (url: string, child: ChildProcess, getStderr: () => string, timeoutMs = 20_000) => {
  const deadline = Date.now() + timeoutMs
  for (;;) {
    if (child.exitCode !== null || child.signalCode !== null) {
      throw new Error(`process exited early (code=${child.exitCode}, signal=${child.signalCode}):\n${getStderr()}`)
    }
    try {
      const res = await fetch(url)
      if (res.status < 500) {
        await res.body?.cancel()
        return
      }
      await res.body?.cancel()
    } catch {
      // keep polling
    }
    if (Date.now() > deadline) {
      throw new Error(`timed out waiting for ${url}:\n${getStderr()}`)
    }
    await new Promise((r) => setTimeout(r, 100))
  }
}

export const startProcess = (
  cmd: string,
  args: string[],
  opts: { cwd: string; env?: NodeJS.ProcessEnv },
): { child: ChildProcess; stderr: () => string; stop: () => Promise<void> } => {
  let errBuf = ''
  const child = spawn(cmd, args, {
    cwd: opts.cwd,
    env: { ...process.env, ...opts.env },
    stdio: ['ignore', 'pipe', 'pipe'],
    detached: true,
  })
  child.stderr?.on('data', (chunk) => {
    errBuf += String(chunk)
  })
  const exitedPromise = once(child, 'exit').then(
    () => true,
    () => true,
  )
  const isExited = () => child.exitCode !== null || child.signalCode !== null
  const stop = async () => {
    if (isExited()) return
    try {
      process.kill(-child.pid!, 'SIGTERM')
    } catch {
      child.kill('SIGTERM')
    }
    const exited = await Promise.race([
      exitedPromise,
      new Promise<boolean>((r) => setTimeout(() => r(false), 3_000)),
    ])
    if (!exited && !isExited()) {
      try {
        process.kill(-child.pid!, 'SIGKILL')
      } catch {
        child.kill('SIGKILL')
      }
      await exitedPromise
    }
  }
  return { child, stderr: () => errBuf, stop }
}

const ADDR_IN_USE = /EADDRINUSE|address already in use|is already in use/i

export const startServerOnFreePort = async (
  spawnForPort: (port: number) => ReturnType<typeof startProcess>,
): Promise<{ port: number; url: string; stop: () => Promise<void> }> => {
  for (let attempt = 0; attempt < 2; attempt++) {
    const port = await freePort()
    const url = `http://127.0.0.1:${port}/`
    const proc = spawnForPort(port)
    try {
      await waitForUrl(url, proc.child, proc.stderr)
      return { port, url, stop: proc.stop }
    } catch (err) {
      await proc.stop()
      if (attempt === 0 && ADDR_IN_USE.test(String(err))) {
        continue
      }
      throw err
    }
  }
  throw new Error('unreachable')
}

export const trackPageErrors = async (
  page: Page,
  opts?: { ignoreConsoleError?: (msg: ConsoleMessage) => boolean },
) => {
  // Silence Chromium's automatic /favicon.ico probe so real 404s still fail console checks.
  await page.route('**/favicon.ico', (route) => route.fulfill({ status: 204 }))
  const errors: string[] = []
  page.on('console', (msg) => {
    if (msg.type() === 'error' && !opts?.ignoreConsoleError?.(msg)) {
      errors.push(`console.error: ${msg.text()}`)
    }
  })
  page.on('pageerror', (err) => {
    errors.push(`pageerror: ${err.message}`)
  })
  return {
    assertNone: () => {
      expect(errors, 'unexpected browser console/page errors').toEqual([])
    },
  }
}
