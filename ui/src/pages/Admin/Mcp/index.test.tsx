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

import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';

import Mcp from './index';

const { getMcpConfig, saveMcpConfig } = vi.hoisted(() => ({
  getMcpConfig: vi.fn(),
  saveMcpConfig: vi.fn().mockResolvedValue(null),
}));
vi.mock('@/services', () => ({ getMcpConfig, saveMcpConfig }));
vi.mock('@/hooks', () => ({ useToast: () => ({ onShow: vi.fn() }) }));
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

test('requires global write access and an explicit per-tool selection', async () => {
  getMcpConfig.mockResolvedValue({
    enabled: true,
    writable: false,
    tools: {},
    enabled_capabilities: ['get_questions'],
    available_tools: [
      { name: 'get_questions', write: false },
      { name: 'ask_question', write: true },
    ],
    type: 'SSE',
    url: 'https://answer.example.com/mcp/sse',
    http_header: 'Authorization: Bearer PAT',
  });
  render(<Mcp />);
  const writeAccess = await screen.findByLabelText('write_access.switch');
  const ask = screen.getByLabelText('tools.ask_question') as HTMLInputElement;
  const read = screen.getByLabelText('tools.get_questions') as HTMLInputElement;
  expect(ask.checked).toBe(false);
  expect(ask.disabled).toBe(true);
  expect(read.checked).toBe(true);
  fireEvent.click(writeAccess);
  expect(ask.disabled).toBe(false);
  expect(ask.checked).toBe(false);
  fireEvent.click(ask);
  fireEvent.click(screen.getByRole('button', { name: 'save' }));
  await waitFor(() =>
    expect(saveMcpConfig).toHaveBeenCalledWith({
      enabled: true,
      writable: true,
      tools: { ask_question: true },
    }),
  );
});
