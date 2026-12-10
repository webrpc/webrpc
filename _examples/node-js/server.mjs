// A webrpc server in plain JavaScript: the generated serveExampleRpc takes a
// web-standard Request and returns a Response, so it runs on node:http here,
// and the same way on express, Bun or Deno. No dependencies.
import http from 'node:http'
import { Readable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { serveExampleRpc, UserNotFoundError } from './server.gen.mjs'

const users = new Map([[1, { id: 1, username: 'alice' }]])

// Each method takes the context you pass to serveExampleRpc, then the request.
const service = {
  async ping(_ctx) {
    return {}
  },
  async getUser(_ctx, { userId }) {
    const user = users.get(userId)
    if (!user) {
      throw new UserNotFoundError({ cause: `no user ${userId}` })
    }
    return { user }
  },
}

export const server = http.createServer(async (req, res) => {
  const hasBody = req.method !== 'GET' && req.method !== 'HEAD'
  const request = new Request(`http://${req.headers.host}${req.url}`, {
    method: req.method,
    headers: req.headers,
    body: hasBody ? Readable.toWeb(req) : undefined,
    duplex: 'half',
  })

  const response = await serveExampleRpc(service, {}, request)
  if (response === null) {
    res.writeHead(404).end()
    return
  }
  res.writeHead(response.status, Object.fromEntries(response.headers))
  res.end(Buffer.from(await response.arrayBuffer()))
})

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  server.listen(4242, () => console.log('listening on http://localhost:4242'))
}
