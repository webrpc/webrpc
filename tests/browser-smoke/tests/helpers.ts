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
    if (child.exitCode !== null) {
      throw new Error(`process exited early with code ${child.exitCode}:\n${getStderr()}`)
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
  const stop = async () => {
    if (child.exitCode !== null) return
    try {
      process.kill(-child.pid!, 'SIGTERM')
    } catch {
      child.kill('SIGTERM')
    }
    const exited = await Promise.race([
      once(child, 'exit').then(() => true),
      new Promise<boolean>((r) => setTimeout(() => r(false), 3_000)),
    ])
    if (!exited && child.exitCode === null) {
      try {
        process.kill(-child.pid!, 'SIGKILL')
      } catch {
        child.kill('SIGKILL')
      }
      await once(child, 'exit').catch(() => {})
    }
  }
  return { child, stderr: () => errBuf, stop }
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
