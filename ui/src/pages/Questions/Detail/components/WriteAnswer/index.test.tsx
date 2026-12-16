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
import { useRef } from 'react';

import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
} from '@testing-library/react';
import { afterEach, expect, test, vi } from 'vitest';

import WriteAnswer from './index';

const { postAnswer } = vi.hoisted(() => ({ postAnswer: vi.fn() }));
vi.mock('@/services', () => ({ postAnswer }));
vi.mock('@/hooks', () => ({ usePromptWithUnload: vi.fn() }));
vi.mock('@/utils/pluginKit', () => ({ useCaptchaPlugin: () => undefined }));
vi.mock('@/stores', () => ({
  writeSettingStore: () => ({ write: { restrict_answer: true } }),
}));
vi.mock('@/utils', () => ({
  guard: { tryNormalLogged: () => true },
  storageExpires: { get: () => null },
  handleFormError: vi.fn(),
  SaveDraft: class {
    save = Object.assign(vi.fn(), { cancel: vi.fn() });

    remove = vi.fn();
  },
}));
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
  Trans: ({ children }) => children,
}));
vi.mock('@/components', () => ({
  // CodeMirror installs its change handler when the editor is created. Keep
  // that original handler here so a later React render cannot hide the race.
  Editor: ({ value, onChange }) => {
    const originalChange = useRef(onChange);
    return (
      <textarea
        aria-label="answer body"
        value={value}
        onChange={(event) => originalChange.current(event.target.value)}
      />
    );
  },
  AITranslateButton: () => null,
  Modal: { confirm: vi.fn() },
  TextArea: () => null,
}));

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.clearAllMocks();
});

test('an editor opened before the startup delay can save later changes', async () => {
  vi.useFakeTimers();
  postAnswer.mockResolvedValue({ info: {} });
  render(<WriteAnswer visible data={{ qid: '123', loggedUserRank: 100 }} />);
  act(() => vi.advanceTimersByTime(100));
  fireEvent.change(screen.getByLabelText('answer body'), {
    target: { value: 'An answer entered after startup.' },
  });
  fireEvent.click(screen.getByRole('button', { name: 'btn_name' }));
  expect(postAnswer).toHaveBeenCalledWith({
    question_id: '123',
    content: 'An answer entered after startup.',
    html: '<p>An answer entered after startup.</p>\n',
  });
  await act(async () => {});
});
