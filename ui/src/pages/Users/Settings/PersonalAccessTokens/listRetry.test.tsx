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

import { cleanup, fireEvent, render, screen } from '@testing-library/react';
import { AxiosError, type AxiosAdapter } from 'axios';
import { SWRConfig } from 'swr';
import { afterEach, expect, test, vi } from 'vitest';

import errorCodeStore from '@/stores/errorCode';
import request from '@/utils/request';

import PersonalAccessTokens from './index';

vi.mock('@/services', () => import('@/services/client/personalAccessTokens'));
vi.mock('@/stores', async () => ({
  errorCodeStore: (await import('@/stores/errorCode')).default,
  siteSecurityStore: () => ({ personal_access_tokens_enabled: true }),
  loggedUserInfoStore: (selector) =>
    selector({ user: { have_password: true } }),
}));
vi.mock('@/components', () => ({ Modal: {} }));
vi.mock('@/hooks', () => ({ useToast: () => ({ onShow: vi.fn() }) }));
vi.mock('@/utils/pluginKit', () => ({ useCaptchaPlugin: () => undefined }));
vi.mock('@/utils/localize', () => ({ getCurrentLang: () => 'en_US' }));
vi.mock('@/utils/guard', () => ({
  isIgnoredPath: () => false,
  IGNORE_PATH_LIST: [],
}));
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

const originalAdapter = request.instance.defaults.adapter;

afterEach(() => {
  cleanup();
  request.instance.defaults.adapter = originalAdapter;
  errorCodeStore.getState().reset();
  vi.restoreAllMocks();
});

test('keeps the PAT page available after a 503 and loads tokens on Retry', async () => {
  const adapter = vi.fn<AxiosAdapter>();
  adapter.mockImplementationOnce(async (config) => {
    throw new AxiosError(
      'Service unavailable',
      'ERR_BAD_RESPONSE',
      config,
      undefined,
      {
        config,
        data: { msg: 'Service unavailable' },
        headers: {},
        status: 503,
        statusText: 'Service Unavailable',
      },
    );
  });
  adapter.mockImplementationOnce(async (config) => ({
    config,
    data: {
      data: [
        {
          id: 1,
          name: 'Recovered token',
          token_suffix: 'abcd',
          scopes: ['question.read'],
          expires_at: 2000000000,
          status: 'active',
        },
      ],
    },
    headers: {},
    status: 200,
    statusText: 'OK',
  }));
  request.instance.defaults.adapter = adapter;
  vi.spyOn(console, 'error').mockImplementation(() => {});

  render(
    <SWRConfig value={{ provider: () => new Map(), shouldRetryOnError: false }}>
      <PersonalAccessTokens />
    </SWRConfig>,
  );

  const retry = await screen.findByRole('button', { name: 'retry' });
  expect(screen.getByRole('alert').textContent).toContain('load_failed');
  expect(errorCodeStore.getState().code).toBe('');
  expect(adapter).toHaveBeenCalledTimes(1);

  fireEvent.click(retry);
  expect(await screen.findByText('Recovered token')).not.toBeNull();
  expect(screen.queryByRole('alert')).toBeNull();
  expect(errorCodeStore.getState().code).toBe('');
  expect(adapter).toHaveBeenCalledTimes(2);
});
