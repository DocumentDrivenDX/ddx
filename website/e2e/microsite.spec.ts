import { test, expect } from '@playwright/test'

test.describe('DDx Microsite', () => {
  test('homepage explains DDx and shows how to open the browser', async ({ page }) => {
    await page.goto('/')
    await expect(page.getByRole('heading', { name: 'Keep project documents in order' })).toBeVisible()
    await expect(page.getByText('DDx keeps a project’s documents', { exact: false })).toBeVisible()
    await expect(page.locator('.ddx-home-install-block')).toContainText('ddx doc browse')
    await expect(page.getByRole('link', { name: 'Get started' }).first()).toBeVisible()
  })

  test('homepage shows the current capabilities', async ({ page }) => {
    await page.goto('/')
    for (const name of ['Link documents', 'Find what needs review', 'Read changes', 'Organize personas']) {
      await expect(page.getByRole('heading', { name })).toBeVisible()
    }
    await expect(page.locator('.ddx-home-demo')).toBeVisible()
  })

  test('homepage fits mobile viewport', async ({ page }) => {
    await page.setViewportSize({ width: 390, height: 844 })
    await page.goto('/')
    await expect(page.getByRole('heading', { name: 'Keep project documents in order' })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Link documents' })).toBeVisible()
    const scrollWidth = await page.evaluate(() => document.documentElement.scrollWidth)
    expect(scrollWidth).toBeLessThanOrEqual(390)
  })

  test('features page describes the browser and personas', async ({ page }) => {
    await page.goto('/features/')
    await expect(page.getByRole('heading', { name: 'Features' })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Document browser' })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Personas and plugins' })).toBeVisible()
  })

  test('getting started page', async ({ page }) => {
    await page.goto('/docs/getting-started/')
    const article = page.locator('article')
    await expect(article.getByText('ddx init').first()).toBeVisible()
    await expect(article.getByText('ddx plugin install ddx').first()).toBeVisible()
    await expect(article.getByText('ddx doc browse').first()).toBeVisible()
  })

  test('CLI reference page leads to document commands', async ({ page }) => {
    await page.goto('/docs/cli/')
    await expect(page.getByRole('heading', { name: 'Documents' })).toBeVisible()
    await expect(page.getByText('ddx doc browse').first()).toBeVisible()
    const retired = ['server', 'run', 'try', 'work', 'bead', 'exec', 'metric', 'checkpoint']
    for (const command of retired) {
      const response = await page.request.get(`/docs/cli/commands/ddx_${command}/`)
      expect(response.status(), command).toBe(404)
    }
  })

  test('skills page', async ({ page }) => {
    await page.goto('/docs/skills/')
    await expect(page.getByRole('heading', { name: 'DDx Skill' })).toBeVisible()
    await expect(page.getByText('@DocumentDrivenDX/ddx-library/ddx')).toBeVisible()
  })

  test('plugins page', async ({ page }) => {
    await page.goto('/docs/plugins/')
    await expect(page.getByRole('heading', { name: 'Plugins' })).toBeVisible()
  })

  test('ecosystem page links to the plugin guide and document demo', async ({ page }) => {
    await page.goto('/docs/ecosystem/')
    await expect(page.getByRole('link', { name: 'plugin guide' })).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Review a document change' })).toBeVisible()
  })

  test('nav links work', async ({ page }) => {
    for (const [name, path] of [['Docs', /\/docs\//], ['Concepts', /\/docs\/concepts/], ['Features', /\/features\//]] as const) {
      await page.goto('/')
      await page.getByRole('navigation').getByRole('link', { name }).click()
      await expect(page).toHaveURL(path)
    }
  })
})
