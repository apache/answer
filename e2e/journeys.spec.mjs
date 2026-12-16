/*
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

import { test, expect } from '@playwright/test';

const database = process.env.E2E_DATABASE || 'sqlite3';
const password = 'AnswerE2E-12345';
const admin = { name: 'e2eadmin', email: 'admin@example.test' };
const author = { name: 'e2eauthor', email: 'author@example.test' };
const responder = { name: 'e2eresponder', email: 'responder@example.test' };
const title = `How does the ${database} end to end journey work?`;
const question =
  'This question checks that the browser can persist and retrieve content from the real database.';
const answer =
  'Use a fresh database, complete the installer, and exercise the public interface with separate users.';
const comment =
  'This confirms that the answer works with a fresh installation.';
let questionURL = '';

/** @param {import('@playwright/test').Page} page */
async function submit(page) {
  await page.locator('form button[type="submit"]').click();
}

/** @param {import('@playwright/test').Page} page
 * @param {{email: string}} user */
async function login(page, user) {
  await page.goto('/users/login');
  await page.getByLabel('Email', { exact: true }).fill(user.email);
  await page.getByLabel('Password', { exact: true }).fill(password);
  await submit(page);
  await expect(page).not.toHaveURL(/\/users\/login/);
}

/** @param {import('@playwright/test').Page} page
 * @param {{name: string, email: string}} user */
async function register(page, user) {
  await page.goto('/users/register');
  await page.locator('#name').fill(user.name);
  await page.locator('#email').fill(user.email);
  await page.locator('#password').fill(password);
  await submit(page);
  await expect(page).not.toHaveURL(/\/users\/register/);
  await expect(page).not.toHaveURL(/status=inactive/);
}

// Keep the suite independent of external avatar/CDN services. All Answer
// requests still reach the real server; no application responses are mocked.
/** @param {import('@playwright/test').BrowserContext} context
 * @param {string} origin */
async function allowSiteRequests(context, origin) {
  await context.route('**/*', (route) => {
    return new URL(route.request().url()).origin === origin
      ? route.continue()
      : route.abort();
  });
}

test.beforeEach(async ({ context, page, baseURL }) => {
  if (!baseURL) throw new Error('A test site URL is required');
  await allowSiteRequests(context, new URL(baseURL).origin);
  // Earning badges is expected during these journeys. Close only award
  // notifications, leaving validation errors and confirmation dialogs visible.
  const award = page.getByRole('dialog').filter({
    has: page.getByRole('heading', { name: 'Congratulations', exact: true }),
  });
  await page.addLocatorHandler(award, async () => {
    await award
      .getByRole('button', { name: 'Close', exact: true })
      .last()
      .click();
  });
});

// Deliberately serial: every backend starts empty and the installer creates the
// users and content needed by the later journeys. Each test gets a new context.
test.describe
  .serial(`fresh installation and user journeys (${database})`, () => {
  test('install through all wizard steps on an empty database', async ({
    page,
  }) => {
    await page.goto('/');
    await expect(page).toHaveURL(/\/install/);
    await page.locator('#lang').selectOption('en_US');
    await page.getByRole('button', { name: 'Next', exact: true }).click();
    await page.locator('#database_engine').selectOption(database);
    if (database === 'sqlite3') {
      await page
        .getByLabel('Database file', { exact: true })
        .fill('/data/answer.db');
    } else {
      await page.getByLabel('Username', { exact: true }).fill('answer');
      await page
        .getByLabel('Password', { exact: true })
        .fill('answer-test-password');
      await page
        .getByLabel('Database host', { exact: true })
        .fill(`${database}:${database === 'mysql' ? 3306 : 5432}`);
      await page.getByLabel('Database name', { exact: true }).fill('answer');
    }
    await page.getByRole('button', { name: 'Next', exact: true }).click();
    await expect(
      page.getByText('The config.yaml file created.', { exact: true }),
    ).toBeVisible();
    await page.getByRole('button', { name: 'Next', exact: true }).click();

    // A missing field must not advance the installer or initialize the DB.
    await page.getByRole('button', { name: 'Next', exact: true }).click();
    await expect(
      page.getByText('Site name cannot be empty.', { exact: true }),
    ).toBeVisible();
    await page.locator('#site_name').fill('Answer E2E');
    await page.locator('#contact_email').fill(admin.email);
    await page.locator('#name').fill(admin.name);
    await page.locator('#password').fill(password);
    await page.locator('#confirm_password').fill(password);
    await page.locator('#email').fill(admin.email);
    await page.getByRole('button', { name: 'Next', exact: true }).click();
    await expect(
      page.getByRole('heading', { name: 'Your site is ready' }),
    ).toBeVisible();
    // Installation exits the server; the Compose restart policy starts it in
    // normal mode. Poll readiness rather than racing that transition.
    await expect
      .poll(
        async () => {
          try {
            const response = await page.request.get('/answer/api/v1/siteinfo', {
              maxRedirects: 0,
            });
            if (response.status() !== 200) return 0;
            const body = await response.json();
            return body.code === 200 &&
              body.data?.general?.name === 'Answer E2E'
              ? 200
              : 0;
          } catch {
            return 0;
          }
        },
        { timeout: 60_000 },
      )
      .toBe(200);
    await page.goto('/');
    await expect(page).not.toHaveURL(/\/install/);
    await expect(
      page
        .getByRole('navigation')
        .getByRole('link', { name: 'Log in', exact: true }),
    ).toBeVisible();
  });

  test('administrator saves registration settings and creates a tag', async ({
    page,
  }) => {
    await login(page, admin);
    await page.goto('/admin/login');
    const verification = page.locator(
      'input[name="require_email_verification"]',
    );
    await expect(verification).toBeChecked();
    await verification.uncheck();
    const saved = page.waitForResponse(
      (r) =>
        r.request().method() === 'PUT' && r.url().includes('/siteinfo/login'),
    );
    await submit(page);
    expect((await saved).ok()).toBeTruthy();
    await page.reload();
    await expect(verification).not.toBeChecked();
    await page.goto('/tags/create');
    await page.locator('#display_name').fill('E2E testing');
    await page.locator('#slug_name').fill('e2e-testing');
    await page
      .locator('.cm-content[contenteditable="true"]')
      .fill('Testing the complete Answer installation and user journeys.');
    await page
      .getByRole('button', { name: 'Post new tag', exact: true })
      .click();
    await expect(page).toHaveURL(/\/tags\/e2e-testing/);
  });

  test('new user registers and can log in again', async ({ page }) => {
    await register(page, author);
    await page.goto('/users/logout');
    await expect(page).not.toHaveURL(/\/users\/logout/);
    await login(page, author);
  });

  test('registered user asks a question with a tag', async ({ page }) => {
    await login(page, author);
    await page.goto('/questions/ask');
    await page.locator('#title').fill(title);
    await page.locator('.cm-content[contenteditable="true"]').fill(question);
    await page.getByPlaceholder('Add tag').fill('e2e-testing');
    await page
      .locator('#a-dropdown-menu')
      .getByText('E2E testing', { exact: true })
      .click();
    await page
      .getByRole('button', { name: 'Post your question', exact: true })
      .click();
    await expect(page).toHaveURL(/\/questions\/\d+/);
    questionURL = page.url();
    await expect(
      page.getByRole('heading', { name: title, exact: true }),
    ).toBeVisible();
    await page.reload();
    await expect(
      page.locator('article').filter({ hasText: question }),
    ).toBeVisible();
  });

  test('another user posts an answer', async ({ page }) => {
    await register(page, responder);
    await page.goto(questionURL);
    await page
      .locator('form')
      .filter({
        has: page.getByRole('button', {
          name: 'Post your answer',
          exact: true,
        }),
      })
      .locator('textarea')
      .click();
    const editor = page.locator('.cm-content[contenteditable="true"]');
    // The draft indicator confirms that the editor's startup guard has opened.
    // Replace this short draft atomically; rapid per-character input can race
    // CodeMirror's controlled-value updates on a busy CI runner.
    await editor.pressSequentially('Draft answer', { delay: 25 });
    await expect(
      page.getByRole('button', { name: 'Discard draft', exact: true }),
    ).toBeVisible();
    await editor.fill(answer);
    await expect(editor).toHaveText(answer);
    await page
      .getByRole('button', { name: 'Post your answer', exact: true })
      .click();
    await expect(page.locator('.answer-item article')).toHaveText(answer);
    await page.reload();
    await expect(page.locator('.answer-item article')).toHaveText(answer);
  });

  test('eligible voter upvotes the question and answer with persistent results', async ({
    page,
  }) => {
    // Fresh users have insufficient reputation to vote under the default
    // policies. The administrator is an eligible third party for both posts.
    await login(page, admin);
    await page.goto(questionURL);
    const questionVote = page.getByTitle('It is useful and clear', {
      exact: true,
    });
    const answerVote = page
      .locator('.answer-item')
      .getByTitle('It is useful', { exact: true });
    await questionVote.click();
    await expect(questionVote).toHaveClass(/active/);
    await answerVote.click();
    await expect(answerVote).toHaveClass(/active/);
    await page.reload();
    await expect(questionVote).toHaveClass(/active/);
    await expect(answerVote).toHaveClass(/active/);
  });

  test('question owner comments and accepts the answer', async ({ page }) => {
    await login(page, author);
    await page.goto(questionURL);
    const item = page.locator('.answer-item');
    await item.getByRole('button', { name: /\bAccept$/ }).click();
    await expect(
      item.getByRole('button', { name: /\bAccepted$/ }),
    ).toBeVisible();
    await item.getByRole('button', { name: /Add comment$/ }).click();
    await item.locator('textarea').fill(comment);
    await item
      .getByRole('button', { name: 'Add comment', exact: true })
      .click();
    await expect(item.getByText(comment, { exact: true })).toBeVisible();
    await page.reload();
    await expect(
      item.getByRole('button', { name: /\bAccepted$/ }),
    ).toBeVisible();
    await expect(item.getByText(comment, { exact: true })).toBeVisible();
  });

  test('owner edits the question and the edit survives a reload', async ({
    page,
  }) => {
    await login(page, author);
    const id = new URL(questionURL).pathname.split('/')[2];
    await page.goto(`/posts/${id}/edit`);
    const body = `${question} The question owner has verified this edit.`;
    await page.locator('.cm-content[contenteditable="true"]').fill(body);
    await page
      .locator('#edit_summary')
      .fill('Clarify the end to end test question.');
    await page.getByRole('button', { name: 'Save edits', exact: true }).click();
    await expect(page).toHaveURL(/\/questions\/\d+/);
    await page.reload();
    await expect(
      page.locator('article').filter({ hasText: body }),
    ).toBeVisible();
  });

  test('anonymous visitor finds persisted content by search and tag', async ({
    page,
  }) => {
    await page.goto(`/search?q=${encodeURIComponent(title)}`);
    // Search can return an answer under the same question title. Select the
    // question result by its destination, rather than assuming a unique name.
    const result = page
      .locator('.page-main')
      .getByRole('link', {
        name: title,
        exact: true,
      })
      .and(page.locator(`a[href="${new URL(questionURL).pathname}"]`));
    await expect(result).toBeVisible();
    await result.click();
    await expect(page.locator('.answer-item article')).toHaveText(answer);
    await expect(page.getByText(comment, { exact: true })).toBeVisible();
    await page.goto('/tags/e2e-testing');
    await expect(
      page
        .locator('.page-main')
        .getByRole('link', { name: title, exact: true }),
    ).toBeVisible();
  });

  test('registration setting persists and prevents new signups', async ({
    page,
    browser,
  }) => {
    await login(page, admin);
    await page.goto('/admin/login');
    const registrations = page.locator('input[name="allow_new_registrations"]');
    await expect(registrations).toBeChecked();
    await registrations.uncheck();
    const saved = page.waitForResponse(
      (r) =>
        r.request().method() === 'PUT' && r.url().includes('/siteinfo/login'),
    );
    await submit(page);
    expect((await saved).ok()).toBeTruthy();
    await page.reload();
    await expect(registrations).not.toBeChecked();
    const context = await browser.newContext();
    await allowSiteRequests(context, new URL(page.url()).origin);
    try {
      const visitor = await context.newPage();
      await visitor.goto(new URL('/users/register', page.url()).href);
      await expect(
        visitor.getByRole('link', { name: /log in/i }).first(),
      ).toBeVisible();
      await expect(visitor.locator('#name')).not.toBeVisible();
      await expect(
        visitor.getByRole('button', { name: 'Sign up', exact: true }),
      ).not.toBeVisible();
    } finally {
      await context.close();
    }
  });
});
