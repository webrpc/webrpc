# tanstack-query

A React app that calls a webrpc service with [TanStack Query](https://tanstack.com/query),
through the `queryOptions` and `mutationOptions` helpers of the generated TypeScript client.
The generated client imports nothing: the helpers return plain options objects that TanStack
Query v5 accepts as they are.

```ts
const todos = useQuery(api.queryOptions.listTodos())

const addTodo = useMutation({
  ...api.mutationOptions.addTodo(),
  onSuccess: () => queryClient.invalidateQueries({ queryKey: api.queryKey.listTodos() }),
})
addTodo.mutate({ title: 'Write docs' })
```

See [webapp/src/App.tsx](./webapp/src/App.tsx). The dev server hosts the generated TypeScript
server in-process ([webapp/vite.config.ts](./webapp/vite.config.ts)), so there is nothing else
to run.

```
make generate  # webapp/src/client.gen.ts and server.gen.ts from service.ridl
make run       # http://localhost:5173
make test      # type-check, then run the helpers against an in-process server
```
