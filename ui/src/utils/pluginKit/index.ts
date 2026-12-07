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

import { RefObject, useSyncExternalStore } from 'react';

import builtin from '@/plugins/builtin';
import * as allPlugins from '@/plugins';
import type * as Type from '@/common/interface';
import { LOGGED_TOKEN_STORAGE_KEY } from '@/common/constants';
import { getPluginsStatus } from '@/services';
import Storage from '@/utils/storage';
import request from '@/utils/request';

import { initI18nResource } from './utils';
import { Plugin, PluginInfo, PluginType } from './interface';

/**
 * This information is to be defined for all components.
 * It may be used for feature upgrades or version compatibility processing.
 *
 * @field slug_name: Unique identity string for the plugin, usually configured in `info.yaml`
 * @field type: The type of plugin is defined and a single type of plugin can have multiple implementations.
 *              For example, a plugin of type `connector` can have a `google` implementation and a `github` implementation.
 *              `PluginRender` automatically renders the plug-in types already included in `PluginType`.
 * @field name: Plugin name, optionally configurable. Usually read from the `i18n` file
 * @field description: Plugin description, optionally configurable. Usually read from the `i18n` file
 */

interface PluginRegistry {
  plugins: Plugin[];
  replacementPlugins: Map<PluginType, Plugin>;
  registeredPlugins: Type.ActivatedPlugin[];
}

class Plugins {
  private registry: PluginRegistry | null = null;

  private refreshVersion = 0;

  private listeners = new Set<() => void>();

  private initializedI18n = new WeakSet<Plugin>();

  private initialization: Promise<void>;

  constructor() {
    this.initialization = this.loadRegistry(this.refreshVersion);
  }

  get registeredPlugins() {
    return this.registry?.registeredPlugins ?? [];
  }

  refresh() {
    this.refreshVersion += 1;
    this.initialization = this.loadRegistry(this.refreshVersion);
    return this.initialization;
  }

  private async loadRegistry(version: number) {
    let enabledPlugins: Type.ActivatedPlugin[] = [];
    try {
      const status = await getPluginsStatus();
      enabledPlugins = (status ?? []).filter((plugin) => plugin.enabled);
    } catch (error) {
      console.warn('[PluginKit] Failed to get plugins status:', error);
      // The status endpoint is unavailable during install. Keep built-ins on
      // first load and retain the current registry if a refresh fails.
      if (this.registry) {
        return;
      }
    }

    const loadedPlugins = await Promise.allSettled(
      enabledPlugins.map(async ({ slug_name }) => {
        const loader = allPlugins[slug_name];
        if (!loader) {
          console.warn(`[PluginKit] Plugin loader not found for: ${slug_name}`);
          return undefined;
        }
        return loader();
      }),
    );

    if (version !== this.refreshVersion) {
      return;
    }

    const registry: PluginRegistry = {
      plugins: [],
      replacementPlugins: new Map(),
      registeredPlugins: enabledPlugins,
    };

    Object.values(builtin).forEach((plugin) => {
      this.register(registry, plugin, plugin.info.slug_name);
    });

    // allSettled preserves registration order even when imports finish out of order.
    loadedPlugins.forEach((result, index) => {
      const { slug_name } = enabledPlugins[index];
      if (result.status === 'rejected') {
        console.error(
          `[PluginKit] Failed to load plugin ${slug_name}:`,
          result.reason,
        );
        return;
      }
      if (result.value) {
        this.register(registry, result.value, slug_name);
      }
    });

    this.registry = registry;
    this.listeners.forEach((listener) => listener());
  }

  private register(registry: PluginRegistry, plugin: Plugin, slugName: string) {
    try {
      const { info } = plugin;
      if (!info?.slug_name || !info.type) {
        return;
      }

      if (
        registry.plugins.some(
          (entry) => entry.info.slug_name === info.slug_name,
        )
      ) {
        console.warn(
          `[PluginKit] Plugin ${info.slug_name} is already registered`,
        );
        return;
      }

      if (info.registrationMode === 'singleton') {
        const existing = registry.replacementPlugins.get(info.type);
        if (existing) {
          console.warn(
            `[PluginKit] Skipping singleton '${info.slug_name}' of type '${info.type}': '${existing.info.slug_name}' is already registered.`,
          );
          return;
        }
      }

      if (plugin.i18nConfig && !this.initializedI18n.has(plugin)) {
        initI18nResource(plugin.i18nConfig);
        this.initializedI18n.add(plugin);
      }
      plugin.activated = true;
      registry.plugins.push(plugin);
      if (info.registrationMode === 'singleton') {
        registry.replacementPlugins.set(info.type, plugin);
      }
    } catch (error) {
      console.error(
        `[PluginKit] Failed to register plugin ${slugName}:`,
        error,
      );
    }
  }

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  getReplacementSnapshot(type: PluginType): Plugin | null | undefined {
    if (!this.registry) {
      return undefined;
    }
    return this.registry.replacementPlugins.get(type) ?? null;
  }

  getPlugin(slug_name: string) {
    return this.getPlugins().find((p) => p.info.slug_name === slug_name);
  }

  getOnePluginHooks(slug_name: string) {
    const plugin = this.getPlugin(slug_name);
    return plugin?.hooks;
  }

  getPlugins() {
    return this.registry?.plugins ?? [];
  }

  async getPluginsAsync() {
    const pending = this.initialization;
    await pending;
    return pending === this.initialization
      ? this.getPlugins()
      : this.getPluginsAsync();
  }
}

const plugins = new Plugins();

const getRoutePlugins = async () => {
  const entries = await plugins.getPluginsAsync();
  return entries.filter((plugin) => plugin.info.type === PluginType.Route);
};

const defaultProps = () => {
  const token = Storage.get(LOGGED_TOKEN_STORAGE_KEY) || '';
  return {
    key: token,
    headers: {
      Authorization: token,
    },
  };
};

const validateRoutePlugin = async (slugName) => {
  let registeredPlugin;
  if (plugins.registeredPlugins.length === 0) {
    const pluginsStatus = await getPluginsStatus();
    registeredPlugin = pluginsStatus.find((p) => p.slug_name === slugName);
  } else {
    registeredPlugin = plugins.registeredPlugins.find(
      (p) => p.slug_name === slugName,
    );
  }

  return Boolean(registeredPlugin?.enabled);
};

const useReplacementPlugin = (type: PluginType) =>
  useSyncExternalStore(plugins.subscribe, () =>
    plugins.getReplacementSnapshot(type),
  );

const mergeRoutePlugins = async (routes) => {
  const routePlugins = await getRoutePlugins();
  if (routePlugins.length === 0) {
    return routes;
  }
  routes.forEach((route) => {
    if (route.page === 'pages/Layout') {
      route.children?.forEach((child) => {
        if (child.page === 'pages/SideNavLayout') {
          routePlugins.forEach((plugin) => {
            const { route: path, slug_name } = plugin.info;
            child.children.push({
              page: plugin.component,
              path,
              loader: async () => {
                const bool = await validateRoutePlugin(slug_name);
                return bool;
              },
              guard: (params) => {
                if (params.loaderData) {
                  return {
                    ok: true,
                  };
                }

                return {
                  ok: false,
                  error: {
                    code: 404,
                  },
                };
              },
            });
          });
        }
      });
    }
  });
  return routes;
};

/**
 * Only used to enhance the capabilities of the markdown editor
 * Add RefObject type to solve the problem of dom being null in hooks
 */
const useRenderHtmlPlugin = (
  element: HTMLElement | RefObject<HTMLElement> | null,
) => {
  plugins
    .getPlugins()
    .filter((plugin) => {
      return (
        plugin.activated &&
        plugin.hooks?.useRender &&
        (plugin.info.type === PluginType.Editor ||
          plugin.info.type === PluginType.Render)
      );
    })
    .forEach((plugin) => {
      plugin.hooks?.useRender?.forEach((hook) => {
        hook(element, request);
      });
    });
};

// Only for render type plugins
const useRenderPlugin = (
  element: HTMLElement | RefObject<HTMLElement> | null,
) => {
  return plugins
    .getPlugins()
    .filter((plugin) => {
      return (
        plugin.activated &&
        plugin.hooks?.useRender &&
        plugin.info.type === PluginType.Render
      );
    })
    .forEach((plugin) => {
      plugin.hooks?.useRender?.forEach((hook) => {
        hook(element, request);
      });
    });
};

// Only one captcha type plug-in can be enabled at the same time
const useCaptchaPlugin = (key: Type.CaptchaKey) => {
  const captcha = plugins
    .getPlugins()
    .filter(
      (plugin) => plugin.info.type === PluginType.Captcha && plugin.activated,
    );
  const pluginHooks = plugins.getOnePluginHooks(captcha[0]?.info.slug_name);
  return pluginHooks?.useCaptcha?.({
    captchaKey: key,
    commonProps: defaultProps(),
  });
};

export type { Plugin, PluginInfo };

export {
  useRenderHtmlPlugin,
  mergeRoutePlugins,
  useCaptchaPlugin,
  useRenderPlugin,
  useReplacementPlugin,
  PluginType,
};
export default plugins;
