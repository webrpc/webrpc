import { isCancelledError, MutationObserver, QueryClient } from '@tanstack/query-core'
import { describe, expect, test, vi } from 'vitest'
import { reactive } from 'vue'
import * as javascript from './catalog.gen.mjs'
import * as typescript from './service.gen'
import { InvalidNameError as ServerInvalidNameError, serveCatalogRpc, type CatalogServer } from './service.gen'

// The TypeScript client and the JavaScript client run the same tests, against
// the TypeScript server. types-js.ts checks the JavaScript client's own types.
const clients = [
  { name: 'typescript', client: typescript },
  { name: 'javascript', client: javascript as unknown as typeof typescript },
]

describe.each(clients)('$name client', ({ client }) => {
  const setup = (count = async (_request: Request) => ({ count: 3 })) => {
    const service = {
      count: vi.fn(count),
      lookup: vi.fn<CatalogServer['lookup']>(async (_ctx, { filter }) => ({ id: filter.ids[0] })),
      async save(_ctx, { name }) {
        if (!name) throw new ServerInvalidNameError()
        return { name }
      },
      async upload(_ctx, { data }) { return { size: data.size } },
      async download() { return new Blob(['download contents']) },
      async intents() { return { intents: [typescript.Intent.Browse] } },
      async ingest() { return {} },
      async watch(_ctx, _req, stream) {
        await stream.write({ n: 1 })
        await stream.write({ n: 2 })
      },
    } satisfies CatalogServer<Request>
    const api = new client.Catalog('http://catalog.test', async (input, init) => {
      const request = new Request(input, init)
      return await serveCatalogRpc(service, request, request) ?? new Response(null, { status: 404 })
    })
    const cache = new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: Infinity } } })
    return { api, cache, service }
  }

  test('concurrent callers share an in-flight request and its cached response', async () => {
    const started = Promise.withResolvers<void>()
    const release = Promise.withResolvers<void>()
    const { api, cache, service } = setup(async () => {
      started.resolve()
      await release.promise
      return { count: 7 }
    })
    const first = cache.fetchQuery(api.queryOptions.count())
    await started.promise
    const second = cache.fetchQuery(api.queryOptions.count())
    release.resolve()
    expect(await Promise.all([first, second])).toEqual([{ count: 7 }, { count: 7 }])
    expect(cache.getQueryData(api.queryKey.count())).toEqual({ count: 7 })
    await cache.fetchQuery(api.queryOptions.count())
    expect(service.count).toHaveBeenCalledTimes(1)
  })

  test('prefetch and ensure share the entry, and a method prefix invalidates only its variants', async () => {
    const { api, cache, service } = setup()
    const first = api.queryOptions.lookup({ filter: { ids: [1n] } })
    const second = api.queryOptions.lookup({ filter: { ids: [2n] } })
    await cache.prefetchQuery(first)
    expect(await cache.ensureQueryData(first)).toEqual({ id: 1n })
    expect(await cache.ensureQueryData(second)).toEqual({ id: 2n })
    await cache.fetchQuery(api.queryOptions.count())
    expect(service.lookup).toHaveBeenCalledTimes(2)
    await cache.invalidateQueries({ queryKey: api.queryKey.lookup() })
    expect(cache.getQueryState(first.queryKey)?.isInvalidated).toBe(true)
    expect(cache.getQueryState(second.queryKey)?.isInvalidated).toBe(true)
    expect(cache.getQueryState(api.queryKey.count())?.isInvalidated).toBe(false)
  })

  test('query options snapshot a nested bigint request for both the key and the wire call', async () => {
    const { api, cache } = setup()
    const id = 2n ** 64n + 1n
    const request = { filter: { ids: [id] } }
    const options = api.queryOptions.lookup(request)
    request.filter.ids[0] = 0n
    const key = ['Catalog', 'lookup', { filter: { ids: [id.toString()] } }]
    expect(JSON.parse(JSON.stringify(options.queryKey))).toEqual(key)
    expect(await cache.fetchQuery(options)).toEqual({ id })
    expect(cache.getQueryData(key)).toEqual({ id })
    expect(cache.getQueryData(api.queryKey.lookup(request))).toBeUndefined()
  })

  test('query options copy a Vue reactive() request, which structuredClone rejects', async () => {
    const { api, cache, service } = setup()
    const id = 2n ** 64n + 1n
    const request = reactive({ filter: { ids: [id] } })
    expect(() => structuredClone(request)).toThrow()
    const options = api.queryOptions.lookup(request)
    request.filter.ids[0] = 0n
    const key = ['Catalog', 'lookup', { filter: { ids: [id.toString()] } }]
    expect(JSON.parse(JSON.stringify(options.queryKey))).toEqual(key)
    expect(await cache.fetchQuery(options)).toEqual({ id })
    expect(service.lookup.mock.calls[0]![1]).toEqual({ filter: { ids: [id] } })
    expect(await api.intents()).toEqual({ intents: ['Browse'] })
  })

  test('a number where a bigint is declared does not throw from query options', () => {
    const { api } = setup()
    const options = api.queryOptions.lookup({ filter: { ids: [5 as unknown as bigint] } })
    expect(JSON.parse(JSON.stringify(options.queryKey))).toEqual(['Catalog', 'lookup', { filter: { ids: [5] } }])
  })

  test('cancelQueries aborts the Request received by the generated server', async () => {
    const started = Promise.withResolvers<Request>()
    const release = Promise.withResolvers<void>()
    const { api, cache } = setup(async request => {
      started.resolve(request)
      await release.promise
      return { count: 1 }
    })
    const options = api.queryOptions.count()
    const result = cache.fetchQuery(options).catch((error: unknown) => error)
    const request = await started.promise
    try {
      expect(request.signal.aborted).toBe(false)
      await cache.cancelQueries({ queryKey: options.queryKey })
      expect(request.signal.aborted).toBe(true)
      expect(isCancelledError(await result)).toBe(true)
      expect(cache.getQueryData(options.queryKey)).toBeUndefined()
    } finally {
      release.resolve()
    }
  })

  test('a stream method streams, and has neither query nor mutation options', async () => {
    const { api } = setup()
    expect('watch' in api.queryOptions).toBe(false)
    expect('watch' in api.mutationOptions).toBe(false)
    const got: number[] = []
    let closed = false
    await api.watch({
      onMessage: (message) => { got.push(message.n) },
      onError: (error) => { throw error },
      onClose: () => { closed = true },
    }).closed
    expect(got).toEqual([1, 2])
    expect(closed).toBe(true)
  })

  test('mutation observers receive success data and declared server errors', async () => {
    const { api, cache } = setup()
    const save = new MutationObserver(cache, api.mutationOptions.save())
    expect(await save.mutate({ name: 'Ada' })).toEqual({ name: 'Ada' })
    await expect(save.mutate({ name: '' })).rejects.toBeInstanceOf(client.InvalidNameError)
    expect(save.getCurrentResult().error).toMatchObject({ code: 1001, status: 400 })
  })

  test('a response body that fails to read is a WebrpcError', async () => {
    for (const status of [200, 500]) {
      const api = new client.Catalog('http://catalog.test', async () => {
        const body = new ReadableStream({ start: controller => controller.error(new TypeError('terminated')) })
        return new Response(body, { status })
      })
      const cache = new QueryClient({ defaultOptions: { queries: { retry: false } } })
      const error = await cache.fetchQuery(api.queryOptions.count()).catch((error: unknown) => error)
      expect(error).toBeInstanceOf(client.WebrpcError)
      expect(error).toBeInstanceOf(client.WebrpcBadResponseError)
      expect(error).toMatchObject({ status, cause: 'res.text(): terminated' })
    }

    // A thrown value that String() can't format still gives a WebrpcError.
    const odd = new client.Catalog('http://catalog.test', async () => new Response(new ReadableStream({
      start: controller => controller.error(Object.create(null)),
    })))
    const oddError = await odd.count().catch((error: unknown) => error)
    expect(oddError).toBeInstanceOf(client.WebrpcBadResponseError)
    expect(oddError).toMatchObject({ cause: 'res.text(): unknown error' })

    // A transport error that arrives after an abort is still a failed read, not the abort.
    const api = new client.Catalog('http://catalog.test', async (_input, init) => new Response(new ReadableStream({
      start(controller) {
        init?.signal?.addEventListener('abort', () => controller.error(new TypeError('terminated')))
      },
    })))
    const abort = new AbortController()
    const result = api.count(undefined, abort.signal).catch((error: unknown) => error)
    await new Promise(resolve => setTimeout(resolve))
    abort.abort()
    expect(await result).toBeInstanceOf(client.WebrpcBadResponseError)
  })

  test('an abort during the body read stays the caller\'s abort', async () => {
    // Like fetch, the body fails with the signal's reason once the request is aborted.
    const opened = () => {
      const started = Promise.withResolvers<void>()
      const api = new client.Catalog('http://catalog.test', async (_input, init) => new Response(new ReadableStream({
        start(controller) {
          init?.signal?.addEventListener('abort', () => controller.error(init.signal!.reason))
          started.resolve()
        },
      })))
      return { api, started: started.promise }
    }

    // Called directly: the AbortError, or the caller's own reason (even NaN), comes back unchanged.
    for (const reason of [undefined, new Error('stop'), NaN]) {
      const { api, started } = opened()
      const abort = new AbortController()
      const result = api.count(undefined, abort.signal).catch((error: unknown) => error)
      await started
      abort.abort(reason)
      const error = await result
      expect(error).not.toBeInstanceOf(client.WebrpcError)
      expect(error).toBe(abort.signal.reason)
      if (reason === undefined) expect(error).toMatchObject({ name: 'AbortError' })
    }

    // Through TanStack Query: cancelling mid-body is a cancellation, not a failed query.
    const { api, started } = opened()
    const cache = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const options = api.queryOptions.count()
    const result = cache.fetchQuery(options).catch((error: unknown) => error)
    await started
    await cache.cancelQueries({ queryKey: options.queryKey })
    expect(isCancelledError(await result)).toBe(true)
    expect(cache.getQueryState(options.queryKey)?.status).toBe('pending')
  })

  test('file uploads and downloads run as mutations', async () => {
    const { api, cache } = setup()
    const upload = new MutationObserver(cache, api.mutationOptions.upload())
    expect(await upload.mutate({ data: new Blob(['hello']) })).toEqual({ size: 5 })
    const download = new MutationObserver(cache, api.mutationOptions.download())
    const file = await download.mutate()
    expect(await (await file.blob()).text()).toBe('download contents')
  })
})
