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

// @vitest-environment jsdom

import { RouterProvider, createMemoryRouter } from 'react-router-dom';

import { act, cleanup, render, screen } from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';

import { getSearchResult } from '@/services';
import type { SearchRes } from '@/common/interface';

import Index from './index';

const { captchaMock } = vi.hoisted(() => ({
  captchaMock: {
    enabled: false,
    check: vi.fn(),
    getCaptcha: vi.fn(() => ({ verify: false })),
    close: vi.fn(),
    handleCaptchaError: vi.fn(),
  },
}));

vi.mock('@/services', () => ({ getSearchResult: vi.fn() }));
vi.mock('@/hooks', () => ({
  usePageTags: () => undefined,
  useSkeletonControl: () => ({ isSkeletonShow: false }),
}));
vi.mock('@/components', () => ({ Pagination: () => null }));
vi.mock('@/utils/pluginKit', () => ({
  useCaptchaPlugin: () => (captchaMock.enabled ? captchaMock : undefined),
}));
vi.mock('@/utils/guard', () => ({ logged: () => ({ ok: false }) }));
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock('./components', () => ({
  Head: () => null,
  SearchHead: ({ count }: { count: number }) => (
    <div data-testid="count">{count}</div>
  ),
  SearchItem: ({ data }: { data: { object: { id: string } } }) => (
    <div>{data.object.id}</div>
  ),
  Tips: () => null,
  Empty: () => null,
  ListLoader: () => null,
  AiCard: () => null,
}));

const mockedSearch = vi.mocked(getSearchResult);

const result = (id: string) =>
  ({
    count: 1,
    list: [{ object: { id } }],
    extra: null,
  }) as unknown as SearchRes;

// Every call to getSearchResult stays pending until the test resolves it.
const holdSearches = () => {
  const resolvers: Record<string, (value: SearchRes) => void> = {};
  mockedSearch.mockImplementation(
    (params) =>
      new Promise<SearchRes>((resolve) => {
        resolvers[params?.q || ''] = resolve;
      }),
  );
  return resolvers;
};

afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  captchaMock.enabled = false;
  captchaMock.getCaptcha.mockReturnValue({ verify: false });
});

test('shows the results of the latest search when an earlier one answers last', async () => {
  const resolvers = holdSearches();

  const router = createMemoryRouter([{ path: '/search', element: <Index /> }], {
    initialEntries: ['/search?q=Apple'],
  });
  render(<RouterProvider router={router} />);
  expect(mockedSearch).toHaveBeenCalledTimes(1);

  await act(async () => {
    await router.navigate('/search?q=Banana');
  });
  expect(mockedSearch).toHaveBeenCalledTimes(2);

  await act(async () => {
    resolvers.Banana(result('banana-question'));
  });
  expect(screen.getByText('banana-question')).not.toBeNull();

  await act(async () => {
    resolvers.Apple(result('apple-question'));
  });
  expect(screen.queryByText('apple-question')).toBeNull();
  expect(screen.getByText('banana-question')).not.toBeNull();
});

test('keeps the loading state until the latest search has answered', async () => {
  const resolvers = holdSearches();

  const router = createMemoryRouter([{ path: '/search', element: <Index /> }], {
    initialEntries: ['/search?q=Apple'],
  });
  render(<RouterProvider router={router} />);
  await act(async () => {
    await router.navigate('/search?q=Banana');
  });

  await act(async () => {
    resolvers.Apple(result('apple-question'));
  });
  // The page is still waiting for "Banana", so SearchHead gets count -1.
  expect(screen.getByTestId('count').textContent).toBe('-1');

  await act(async () => {
    resolvers.Banana(result('banana-question'));
  });
  expect(screen.getByTestId('count').textContent).toBe('1');
});

test('drops a captcha callback from earlier search parameters', async () => {
  const resolvers = holdSearches();
  const callbacks: Array<() => void> = [];
  captchaMock.enabled = true;
  captchaMock.check.mockImplementation((callback: () => void) => {
    callbacks.push(callback);
    return false;
  });

  const router = createMemoryRouter([{ path: '/search', element: <Index /> }], {
    initialEntries: ['/search?q=Apple'],
  });
  render(<RouterProvider router={router} />);
  expect(callbacks).toHaveLength(1);
  expect(mockedSearch).not.toHaveBeenCalled();

  // The query changes while the CAPTCHA is still loading, so the captcha
  // hook does not replace its stored callback yet.
  await act(async () => {
    await router.navigate('/search?q=Banana');
  });
  expect(callbacks).toHaveLength(2);

  // Completing the CAPTCHA with the stale callback must not start Apple.
  await act(async () => {
    callbacks[0]();
  });
  expect(mockedSearch).not.toHaveBeenCalled();

  await act(async () => {
    callbacks[1]();
  });
  expect(mockedSearch).toHaveBeenCalledTimes(1);
  expect(mockedSearch.mock.calls[0][0]?.q).toBe('Banana');

  await act(async () => {
    resolvers.Banana(result('banana-question'));
  });
  expect(screen.getByText('banana-question')).not.toBeNull();
});
