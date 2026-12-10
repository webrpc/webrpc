// An in-memory implementation of the Todos service, served by the generated
// TypeScript server from the Vite dev server (vite.config.ts) and the tests.
import { EmptyTitleError, type Todo, TodoNotFoundError, type TodosServer } from './server.gen.ts'

export const createTodosService = (): TodosServer<null> => {
  const todos: Todo[] = [{ id: 1, title: 'Try webrpc with TanStack Query', done: false }]
  let nextId = 2

  return {
    async listTodos() {
      return { todos }
    },
    async addTodo(_ctx, { title }) {
      if (title.trim() === '') {
        throw new EmptyTitleError()
      }
      const todo = { id: nextId++, title: title.trim(), done: false }
      todos.push(todo)
      return { todo }
    },
    async setDone(_ctx, { id, done }) {
      const todo = todos.find((t) => t.id === id)
      if (!todo) {
        throw new TodoNotFoundError({ cause: `no todo ${id}` })
      }
      todo.done = done
      return { todo }
    },
  }
}
