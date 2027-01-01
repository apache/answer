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
import { cleanup, render } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';

import DiffContent from './index';

vi.mock('@/components', () => ({ Tag: () => null }));
vi.mock('@/utils', () => vi.importActual('@/utils/common'));

afterEach(cleanup);

function visibleText(element: Element, hiddenClass: string) {
  const copy = element.cloneNode(true) as Element;
  copy.querySelectorAll(`.${hiddenClass}`).forEach((node) => node.remove());
  return copy.textContent;
}

describe('DiffContent', () => {
  it.each([
    ['say "yes"', "say 'yes'"],
    ['if (a < b)', 'if (a > b)'],
    ['a & b', 'a < b'],
    ['<b>text</b>', '<i>text</i>'],
    ['&lt;', '&gt;'],
  ])('shows the change from %s to %s', (before, after) => {
    const { container } = render(
      <DiffContent
        objectType="question"
        oldData={{ title: before, original_text: before, tags: [] }}
        newData={{ title: after, original_text: after, tags: [] }}
      />,
    );

    [
      container.querySelector('h5') as Element,
      container.querySelector('.pre-line') as Element,
    ].forEach((element) => {
      expect(visibleText(element, 'review-text-delete')).toBe(after);
      expect(visibleText(element, 'review-text-add')).toBe(before);
    });
  });

  it('shows a title with a tag as it was written', () => {
    const { container } = render(
      <DiffContent
        objectType="question"
        newData={{ title: 'How to use <br>', original_text: '', tags: [] }}
      />,
    );

    expect(container.querySelector('h5')?.textContent).toBe('How to use <br>');
  });
});
