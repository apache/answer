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

import { beforeEach, describe, expect, it, vi } from 'vitest';

import type { ActivatedPlugin } from '@/common/interface';

import { PluginType, type Plugin } from './interface';

const { getPluginsStatus, loadFirst, loadSecond, loadRoute, initI18nResource } =
  vi.hoisted(() => ({
    getPluginsStatus: vi.fn<() => Promise<ActivatedPlugin[]>>(),
    loadFirst: vi.fn<() => Promise<Plugin>>(),
    loadSecond: vi.fn<() => Promise<Plugin>>(),
    loadRoute: vi.fn<() => Promise<Plugin>>(),
    initI18nResource: vi.fn(),
  }));

vi.mock('@/plugins', () => ({
  first: loadFirst,
  second: loadSecond,
  route: loadRoute,
}));
vi.mock('@/plugins/builtin', () => ({ default: {} }));
vi.mock('@/services', () => ({ getPluginsStatus }));
vi.mock('@/utils/storage', () => ({ default: {} }));
vi.mock('@/utils/request', () => ({ default: {} }));
vi.mock('./utils', () => ({ initI18nResource }));

const plugin = (
  slug_name: string,
  type: PluginType,
  registrationMode?: 'singleton',
): Plugin => ({
  info: { slug_name, type, registrationMode },
  component: () => null,
});

const first = plugin('first', PluginType.EditorReplacement, 'singleton');
const second = plugin('second', PluginType.EditorReplacement, 'singleton');
const route = plugin('route', PluginType.Route);
route.info.route = 'qa-route';

const status = (...slugs: string[]) =>
  slugs.map((slug_name) => ({ slug_name, enabled: true }));

const deferred = <T>() => {
  let resolve!: (value: T) => void;
  const promise = new Promise<T>((resolvePromise) => {
    resolve = resolvePromise;
  });
  return { promise, resolve };
};

const getKit = async () => (await import('./index')).default;

describe('PluginKit registration', () => {
  beforeEach(() => {
    vi.resetModules();
    getPluginsStatus.mockReset().mockResolvedValue([]);
    loadFirst.mockReset().mockResolvedValue(first);
    loadSecond.mockReset().mockResolvedValue(second);
    loadRoute.mockReset().mockResolvedValue(route);
    initI18nResource.mockReset();
  });

  it('publishes the replacement after each successful enable or disable', async () => {
    const kit = await getKit();
    await kit.getPluginsAsync();
    const snapshots: Array<Plugin | null | undefined> = [];
    const unsubscribe = kit.subscribe(() => {
      snapshots.push(kit.getReplacementSnapshot(PluginType.EditorReplacement));
    });

    getPluginsStatus.mockResolvedValueOnce(status('first'));
    await kit.refresh();
    getPluginsStatus.mockResolvedValueOnce([
      { slug_name: 'first', enabled: false },
    ]);
    await kit.refresh();
    getPluginsStatus.mockResolvedValueOnce(status('first'));
    await kit.refresh();
    unsubscribe();
    await kit.refresh();

    expect(snapshots).toEqual([first, null, first]);
    expect(kit.getPlugin('first')).toBeUndefined();
  });

  it('keeps the first singleton in registration order and initializes later routes', async () => {
    getPluginsStatus.mockResolvedValue(status('first', 'second', 'route'));
    const delayedFirst = deferred<Plugin>();
    loadFirst.mockReturnValue(delayedFirst.promise);
    const { default: kit, mergeRoutePlugins } = await import('./index');
    await vi.waitFor(() => expect(loadSecond).toHaveBeenCalled());
    expect(
      kit.getReplacementSnapshot(PluginType.EditorReplacement),
    ).toBeUndefined();
    delayedFirst.resolve(first);
    const routes = [
      {
        page: 'pages/Layout',
        children: [{ page: 'pages/SideNavLayout', children: [] }],
      },
    ];
    const result = await mergeRoutePlugins(routes);

    expect(kit.getReplacementSnapshot(PluginType.EditorReplacement)).toBe(
      first,
    );
    expect(kit.getPlugins()).toEqual([first, route]);
    expect(result[0].children[0].children).toMatchObject([
      { path: 'qa-route' },
    ]);
  });

  it('registers the next singleton when the first could not initialize', async () => {
    getPluginsStatus.mockResolvedValue(status('first', 'second', 'route'));
    loadFirst.mockResolvedValue({ ...first, i18nConfig: {} });
    initI18nResource.mockImplementationOnce(() => {
      throw new Error('invalid translations');
    });
    const kit = await getKit();
    await kit.getPluginsAsync();

    expect(kit.getReplacementSnapshot(PluginType.EditorReplacement)).toBe(
      second,
    );
    expect(kit.getPlugins()).toEqual([second, route]);
  });

  it('ignores older concurrent refreshes and retains the registry on failure', async () => {
    getPluginsStatus.mockResolvedValueOnce(status('first'));
    const kit = await getKit();
    await kit.getPluginsAsync();

    const delayedStatus = deferred<ActivatedPlugin[]>();
    getPluginsStatus.mockReturnValueOnce(delayedStatus.promise);
    const oldRefresh = kit.refresh();
    getPluginsStatus.mockResolvedValueOnce(status('second'));
    await kit.refresh();
    delayedStatus.resolve(status('first'));
    await oldRefresh;

    getPluginsStatus.mockRejectedValueOnce(new Error('network error'));
    await kit.refresh();

    expect(kit.getReplacementSnapshot(PluginType.EditorReplacement)).toBe(
      second,
    );
    expect(kit.getPlugins()).toEqual([second]);
  });
});
