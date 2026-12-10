import { expect, test } from '@playwright/test'
import path from 'node:path'
import { freePort, REPO_ROOT, startProcess, trackPageErrors, waitForUrl } from './helpers'

test('tanstack-query: initial query, addTodo mutation, and setDone mutation', async ({ page }) => {
  const port = await freePort()
  const webappDir = path.join(REPO_ROOT, '_examples/tanstack-query/webapp')
  const vite = startProcess('pnpm', ['exec', 'vite', '--host', '127.0.0.1', '--port', String(port), '--strictPort'], {
    cwd: webappDir,
  })

  try {
    const url = `http://127.0.0.1:${port}/`
    await waitForUrl(url, vite.child, vite.stderr)

    const errs = await trackPageErrors(page)
    await page.goto(url)

    // Initial listTodos query renders the seeded todo.
    await expect(page.locator('ul li')).toContainText(['Try webrpc with TanStack Query'])

    // addTodo mutation appends a new item and clears the input.
    const input = page.locator('input[placeholder="What needs doing?"]')
    await input.fill('Ship browser smoke tests')
    await page.locator('button[type="submit"]').click()

    const newItem = page.locator('ul li', { hasText: 'Ship browser smoke tests' })
    await expect(newItem).toBeVisible()
    await expect(input).toHaveValue('')

    // setDone mutation toggles the checkbox.
    const checkbox = newItem.locator('input[type="checkbox"]')
    await expect(checkbox).not.toBeChecked()
    await checkbox.click()
    await expect(checkbox).toBeChecked()

    errs.assertNone()
  } finally {
    await vite.stop()
  }
})
