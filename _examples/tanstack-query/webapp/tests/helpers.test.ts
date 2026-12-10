// The generated queryOptions and mutationOptions helpers, run by TanStack Query's
// QueryClient against the generated server in-process.
import { MutationObserver, QueryClient } from '@tanstack/query-core'
import { queryOptions } from '@tanstack/react-query'
import { expect, test } from 'vitest'
import { EmptyTitleError, type ListTodosResponse, Todos, WebrpcRequestFailedError } from '../src/client.gen'
import { serveTodosRpc } from '../src/server.gen'
import { createTodosService } from '../src/service'
import { Accounts } from './bigint.gen'

const setup = () => {
  const service = createTodosService()
  const signals: AbortSignal[] = []
  // Like fetch, it rejects once the request's signal is aborted.
  const fetchLocal: typeof fetch = async (input, init) => {
    if (init?.signal) signals.push(init.signal)
    init?.signal?.throwIfAborted()
    const response = await serveTodosRpc(service, null, new Request(input as string, init))
    return response ?? new Response(null, { status: 404 })
  }
  return { api: new Todos('http://localhost', fetchLocal), queryClient: new QueryClient(), signals }
}

test('queryOptions fetches and caches under queryKey', async () => {
  const { api, queryClient } = setup()
  const { todos } = await queryClient.query(api.queryOptions.listTodos())
  expect(todos.map((t) => t.title)).toEqual(['Try webrpc with TanStack Query'])
  // The plain options carry no data type on the key: name it, or wrap them in TanStack's queryOptions().
  expect(queryClient.getQueryData<ListTodosResponse>(api.queryKey.listTodos())).toEqual({ todos })
})

test('mutationOptions runs the method, and invalidation refetches by key', async () => {
  const { api, queryClient } = setup()
  await queryClient.query(api.queryOptions.listTodos())

  const addTodo = new MutationObserver(queryClient, api.mutationOptions.addTodo())
  const { todo } = await addTodo.mutate({ title: 'Ship it' })
  expect(todo).toEqual({ id: 2, title: 'Ship it', done: false })
  expect(queryClient.getMutationCache().find({ mutationKey: ['Todos', 'addTodo'] })).toBeDefined()

  // The service name prefixes every key, so ['Todos'] invalidates them all.
  await queryClient.invalidateQueries({ queryKey: ['Todos'], refetchType: 'all' })
  const list = queryClient.getQueryData<ListTodosResponse>(api.queryKey.listTodos())
  expect(list?.todos.map((t) => t.title)).toEqual(['Try webrpc with TanStack Query', 'Ship it'])
})

test('errors are webrpc error classes', async () => {
  const { api, queryClient } = setup()
  const addTodo = new MutationObserver(queryClient, api.mutationOptions.addTodo())
  await expect(addTodo.mutate({ title: ' ' })).rejects.toBeInstanceOf(EmptyTitleError)
})

test('cancelling the query aborts the request', async () => {
  const { api, queryClient, signals } = setup()
  const pending = queryClient.query(api.queryOptions.listTodos())
  await queryClient.cancelQueries({ queryKey: api.queryKey.listTodos() })
  // TanStack rejects with its CancelledError, and the request's signal is aborted.
  await expect(pending).rejects.toThrow()
  expect(signals[0]?.aborted).toBe(true)

  // Called directly, the client reports an aborted fetch as a failed request.
  await expect(api.listTodos(undefined, AbortSignal.abort())).rejects.toBeInstanceOf(WebrpcRequestFailedError)
})

test("TanStack's queryOptions() accepts the helpers and types the key", async () => {
  const { api, queryClient } = setup()
  const options = queryOptions(api.queryOptions.listTodos())
  await queryClient.query(options)
  // Typed as ListTodosResponse | undefined, with no type argument.
  const data = queryClient.getQueryData(options.queryKey)
  expect(data?.todos).toHaveLength(1)
})

test('query keys hold BigInt values as decimal strings', async () => {
  const bodies: string[] = []
  const fetchLocal: typeof fetch = async (_input, init) => {
    bodies.push(String(init?.body))
    return new Response('{"balance":"7"}', { headers: { 'Content-Type': 'application/json' } })
  }
  const api = new Accounts('http://localhost', fetchLocal)
  const queryClient = new QueryClient()
  const req = { accountId: 2n ** 64n, filter: { minAmounts: [1n] } }

  // TanStack hashes a key with JSON.stringify, which throws on a BigInt.
  const key = api.queryKey.getBalance(req)
  expect(key).toEqual(['Accounts', 'getBalance', { accountId: '18446744073709551616', filter: { minAmounts: ['1'] } }])
  expect(() => JSON.stringify(key)).not.toThrow()

  // The request and the response keep their BigInt values.
  const { balance } = await queryClient.query(api.queryOptions.getBalance(req))
  expect(balance).toBe(7n)
  expect(req.accountId).toBe(2n ** 64n)
  expect(bodies).toEqual(['{"accountId":"18446744073709551616","filter":{"minAmounts":["1"]}}'])
  expect(queryClient.getQueryData(key)).toEqual({ balance: 7n })
})

test('the key and the request share one copy of req', async () => {
  const bodies: string[] = []
  const fetchLocal: typeof fetch = async (_input, init) => {
    bodies.push(String(init?.body))
    return new Response('{"balance":"7"}', { headers: { 'Content-Type': 'application/json' } })
  }
  const api = new Accounts('http://localhost', fetchLocal)
  const req = { accountId: 1n, filter: { minAmounts: [1n] } }
  const options = api.queryOptions.getBalance(req)

  // Changing req after the options exist reaches neither the key nor the request.
  req.accountId = 2n
  req.filter.minAmounts.push(5n)
  await new QueryClient().query(options)
  expect(options.queryKey).toEqual(['Accounts', 'getBalance', { accountId: '1', filter: { minAmounts: ['1'] } }])
  expect(bodies).toEqual(['{"accountId":"1","filter":{"minAmounts":["1"]}}'])
})

test('queryKey without a request is the prefix of every query of the method', async () => {
  const fetchLocal: typeof fetch = async () => new Response('{"balance":"7"}', { headers: { 'Content-Type': 'application/json' } })
  const api = new Accounts('http://localhost', fetchLocal)
  const queryClient = new QueryClient()
  const first = api.queryOptions.getBalance({ accountId: 1n, filter: { minAmounts: [] } })
  const second = api.queryOptions.getBalance({ accountId: 2n, filter: { minAmounts: [] } })
  await Promise.all([queryClient.query(first), queryClient.query(second)])

  expect(api.queryKey.getBalance()).toEqual(['Accounts', 'getBalance'])
  await queryClient.invalidateQueries({ queryKey: api.queryKey.getBalance(), refetchType: 'none' })
  expect(queryClient.getQueryState(first.queryKey)?.isInvalidated).toBe(true)
  expect(queryClient.getQueryState(second.queryKey)?.isInvalidated).toBe(true)
})
