import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { type SubmitEvent, useState } from 'react'
import { api } from './api'
import { WebrpcError } from './client.gen'

// TanStack Query types an error as Error: an abort or your own code can throw one too.
// Narrow it to read the fields of a webrpc error.
const errorText = (error: Error) => (error instanceof WebrpcError ? `${error.message} (${error.name})` : error.message)

export const App = () => {
  const queryClient = useQueryClient()
  const [title, setTitle] = useState('')

  // The query's key is api.queryKey.listTodos(), and its AbortSignal cancels the request.
  const todos = useQuery(api.queryOptions.listTodos())

  // After a change, refetch the list through its key.
  const refetchTodos = () => queryClient.invalidateQueries({ queryKey: api.queryKey.listTodos() })

  const addTodo = useMutation({
    ...api.mutationOptions.addTodo(),
    onSuccess: (_data, added) => {
      // Clear the input, unless the user has typed something new since submitting.
      setTitle((current) => (current === added.title ? '' : current))
      return refetchTodos()
    },
  })

  const setDone = useMutation({ ...api.mutationOptions.setDone(), onSuccess: refetchTodos })

  const onSubmit = (event: SubmitEvent<HTMLFormElement>) => {
    event.preventDefault()
    addTodo.mutate({ title })
  }

  return (
    <main>
      <h1>Todos</h1>
      <form onSubmit={onSubmit}>
        <input value={title} onChange={(event) => setTitle(event.target.value)} placeholder="What needs doing?" />
        <button type="submit" disabled={addTodo.isPending}>Add</button>
      </form>
      {/* Errors are generated webrpc error classes, such as EmptyTitleError. */}
      {addTodo.error && <p role="alert">{errorText(addTodo.error)}</p>}

      {todos.isPending && <p>Loading…</p>}
      {todos.error && <p role="alert">{errorText(todos.error)}</p>}
      <ul>
        {todos.data?.todos.map((todo) => (
          <li key={todo.id}>
            <label>
              <input type="checkbox" checked={todo.done} onChange={(event) => setDone.mutate({ id: todo.id, done: event.target.checked })} />
              {todo.title}
            </label>
          </li>
        ))}
      </ul>
    </main>
  )
}
