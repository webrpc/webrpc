import { request } from 'node:http'
import { once } from 'node:events'
import { createServer } from 'vite'
import { expect, test } from 'vitest'

test('Vite serves a bodyless POST without a Content-Type', async () => {
  const server = await createServer({ server: { host: '127.0.0.1', port: 0, hmr: false } })
  try {
    await server.listen()
    const address = server.httpServer!.address()
    if (!address || typeof address === 'string') throw new Error('expected a listening TCP port')
    const req = request({ hostname: '127.0.0.1', port: address.port, method: 'POST', path: '/rpc/Todos/ListTodos' })
    req.removeHeader('Content-Length')
    req.removeHeader('Transfer-Encoding')
    const response = once(req, 'response')
    req.end()
    const [res] = await response
    res.resume()
    expect(res.statusCode).toBe(200)
  } finally {
    await server.close()
  }
})
