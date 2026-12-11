import type { IncomingMessage, ServerResponse } from 'node:http'
import { Readable } from 'node:stream'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'
import { serveTodosRpc } from './src/server.gen.ts'
import { createTodosService } from './src/service.ts'

// webrpcServer hosts the generated TypeScript server on the Vite dev server, so
// the example runs as one process. In production, serve it from your own backend.
const webrpcServer = (): Plugin => ({
  name: 'webrpc-server',
  configureServer(server) {
    const service = createTodosService()
    server.middlewares.use(async (req: IncomingMessage, res: ServerResponse, next: (err?: unknown) => void) => {
      try {
        const framed = req.headers['transfer-encoding'] !== undefined || Number(req.headers['content-length']) > 0
        const request = new Request(`http://${req.headers.host}${req.url}`, {
          method: req.method ?? 'GET',
          headers: req.headers as Record<string, string>,
          body: framed && req.method !== 'GET' && req.method !== 'HEAD' ? (Readable.toWeb(req) as ReadableStream) : null,
          duplex: 'half',
        } as RequestInit)
        const response = await serveTodosRpc(service, null, request)
        if (response === null) {
          next()
          return
        }
        res.writeHead(response.status, Object.fromEntries(response.headers))
        res.end(Buffer.from(await response.arrayBuffer()))
      } catch (err) {
        // A bad request line or a failing handler goes to Vite's error handler, not an unhandled rejection.
        next(err)
      }
    })
  },
})

export default defineConfig({
  plugins: [react(), webrpcServer()],
})
