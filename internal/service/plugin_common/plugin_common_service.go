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

package plugin_common

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"sync"
	"time"

	"github.com/apache/answer/internal/base/data"
	"github.com/apache/answer/internal/base/pluginconfig"
	"github.com/apache/answer/internal/repo/search_sync"
	"github.com/apache/answer/internal/repo/vector_search_sync"
	"github.com/apache/answer/internal/service/vector_sync"

	pacmancache "github.com/segmentfault/pacman/cache"
	"github.com/segmentfault/pacman/errors"
	"github.com/segmentfault/pacman/log"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/internal/service/config"
	"github.com/apache/answer/internal/service/importer"
	"github.com/apache/answer/plugin"
)

type PluginConfigRepo interface {
	SavePluginConfig(ctx context.Context, pluginSlugName, configValue string) (err error)
	GetPluginConfig(ctx context.Context, slug string) (*entity.PluginConfig, error)
	GetPluginConfigAll(ctx context.Context) (pluginConfigs []*entity.PluginConfig, err error)
}

type PluginUserConfigRepo interface {
	SaveUserPluginConfig(ctx context.Context, userID string, pluginSlugName, configValue string) (err error)
	GetPluginUserConfig(ctx context.Context, userID, pluginSlugName string) (
		pluginUserConfig *entity.PluginUserConfig, exist bool, err error)
	GetPluginUserConfigPage(ctx context.Context, page, pageSize int) (
		pluginUserConfigs []*entity.PluginUserConfig, total int64, err error)
	DeleteUserPluginConfig(ctx context.Context, userID string) (err error)
}

// PluginCommonService user service
type PluginCommonService struct {
	configService        *config.ConfigService
	pluginConfigRepo     PluginConfigRepo
	pluginUserConfigRepo PluginUserConfigRepo
	data                 *data.Data
	importerService      *importer.ImporterService
	pluginStatusMu       sync.RWMutex
	pluginStatusExpires  time.Time
	pluginConfigMu       sync.Mutex
	pluginConfigValues   map[string]string
	pluginConfigVersions map[string]uint64
}

const (
	pluginStatusTTL             = time.Minute
	pluginConfigRefreshInterval = time.Minute
	pluginStatusUpdateAttempts  = 10
)

// NewPluginCommonService new report service
func NewPluginCommonService(
	pluginConfigRepo PluginConfigRepo,
	pluginUserConfigRepo PluginUserConfigRepo,
	configService *config.ConfigService,
	data *data.Data,
	importerService *importer.ImporterService,
) *PluginCommonService {
	p := &PluginCommonService{
		configService:        configService,
		pluginConfigRepo:     pluginConfigRepo,
		pluginUserConfigRepo: pluginUserConfigRepo,
		data:                 data,
		importerService:      importerService,
		pluginConfigValues:   make(map[string]string),
		pluginConfigVersions: make(map[string]uint64),
	}
	p.initPluginData()
	p.initPluginUserConfig()
	plugin.StatusManager.SetRefreshFunc(func() {
		p.refreshPluginStatus(context.Background())
	})
	p.startPluginConfigRefresh()
	return p
}

// UpdatePluginStatus update plugin status
func (ps *PluginCommonService) UpdatePluginStatus(ctx context.Context, pluginSlugName string, enabled bool) error {
	ps.pluginStatusMu.Lock()
	previousLocalStatus, err := plugin.StatusManager.MarshalJSON()
	if err != nil {
		ps.pluginStatusMu.Unlock()
		return errors.InternalServer(reason.UnknownError).WithError(err)
	}

	for range pluginStatusUpdateAttempts {
		current, err := ps.configService.GetStringValueFromDB(ctx, constant.PluginStatus)
		if err != nil {
			ps.pluginStatusMu.Unlock()
			return err
		}

		updated, err := plugin.StatusManager.UpdateJSON([]byte(current), pluginSlugName, enabled)
		if err != nil {
			ps.pluginStatusMu.Unlock()
			return errors.InternalServer(reason.UnknownError).WithError(err)
		}

		swapped, err := ps.configService.CompareAndSwapConfig(
			ctx, constant.PluginStatus, current, string(updated))
		if err != nil {
			ps.pluginStatusMu.Unlock()
			return err
		}
		if !swapped {
			continue
		}

		if err := plugin.StatusManager.UnmarshalJSON(updated); err != nil {
			ps.pluginStatusMu.Unlock()
			return errors.InternalServer(reason.UnknownError).WithError(err)
		}
		ps.pluginStatusExpires = time.Now().Add(pluginStatusTTL)
		activatedPlugins, err := newlyEnabledPluginNames(previousLocalStatus, updated)
		ps.pluginStatusMu.Unlock()
		if err != nil {
			return errors.InternalServer(reason.UnknownError).WithError(err)
		}
		for _, slugName := range activatedPlugins {
			ps.applyPluginActivation(ctx, slugName)
		}
		return nil
	}

	ps.pluginStatusMu.Unlock()
	return errors.InternalServer(reason.UnknownError).WithError(
		fmt.Errorf("plugin status changed concurrently; retry the request"))
}

func newlyEnabledPluginNames(previousJSON, updatedJSON []byte) ([]string, error) {
	previous := make(map[string]bool)
	updated := make(map[string]bool)
	if len(previousJSON) > 0 {
		if err := json.Unmarshal(previousJSON, &previous); err != nil {
			return nil, err
		}
	}
	if len(updatedJSON) > 0 {
		if err := json.Unmarshal(updatedJSON, &updated); err != nil {
			return nil, err
		}
	}
	activated := make([]string, 0)
	for slugName, enabled := range updated {
		if enabled && !previous[slugName] {
			activated = append(activated, slugName)
		}
	}
	return activated, nil
}

func (ps *PluginCommonService) applyPluginActivation(ctx context.Context, slug string) {
	lock := pluginconfig.LockFor(slug)
	activate := func(ctx context.Context) {
		err := ps.loadActivatedPluginLocked(ctx, slug)
		lock.Unlock()
		if err != nil {
			log.Errorf("refresh plugin config after activation failed: %s %v", slug, err)
			return
		}
		ps.registerPluginConfigDependents(ctx, slug)
	}
	if lock.TryLock() {
		activate(ctx)
		return
	}

	// ConfigReceiver can discover its own activation via IsEnabled. Wait for
	// the in-flight callback outside its call stack, then read the latest value.
	go func() {
		lock.Lock()
		activate(context.Background())
	}()
}

// ConfigReceiver may mutate the live client before returning an error. Forget
// the last success so reverting to that same value still reloads the plugin.
// Advancing the version also rejects snapshots read before the failed write.
func (ps *PluginCommonService) invalidatePluginConfig(slug string) {
	ps.pluginConfigMu.Lock()
	delete(ps.pluginConfigValues, slug)
	if ps.pluginConfigVersions == nil {
		ps.pluginConfigVersions = make(map[string]uint64)
	}
	ps.pluginConfigVersions[slug]++
	ps.pluginConfigMu.Unlock()
}

// Only load the activated plugin. A different plugin's ConfigReceiver may
// already hold its lock, and its next refresh must still register its syncer.
func (ps *PluginCommonService) loadActivatedPluginLocked(ctx context.Context, slug string) error {
	if ps.pluginConfigRepo == nil {
		return nil
	}
	// Reject older in-flight snapshots and allow a failed load to be retried
	// on the next tick even if the stored value has not changed.
	ps.invalidatePluginConfig(slug)

	cfg, err := ps.pluginConfigRepo.GetPluginConfig(ctx, slug)
	if err != nil || cfg == nil {
		return err
	}
	_, err = ps.applyStoredPluginConfigLocked(cfg)
	return err
}

// UpdatePluginConfig update plugin config
func (ps *PluginCommonService) UpdatePluginConfig(ctx context.Context, req *schema.UpdatePluginConfigReq) (err error) {
	configValue, err := json.Marshal(req.ConfigFields)
	if err != nil {
		return errors.InternalServer(reason.UnknownError).WithError(err)
	}

	configLock := pluginconfig.LockFor(req.PluginSlugName)
	configLock.Lock()
	err = plugin.CallConfig(func(fn plugin.Config) error {
		if fn.Info().SlugName == req.PluginSlugName {
			return fn.ConfigReceiver(configValue)
		}
		return nil
	})
	if err == nil {
		err = ps.pluginConfigRepo.SavePluginConfig(ctx, req.PluginSlugName, string(configValue))
	}
	if err != nil {
		ps.invalidatePluginConfig(req.PluginSlugName)
		configLock.Unlock()
		return err
	}
	ps.recordPluginConfig(req.PluginSlugName, string(configValue))
	configLock.Unlock()

	ps.registerPluginConfigDependents(ctx, req.PluginSlugName)
	return nil
}

func (ps *PluginCommonService) recordPluginConfig(slug, value string) {
	ps.pluginConfigMu.Lock()
	defer ps.pluginConfigMu.Unlock()
	if ps.pluginConfigValues == nil {
		ps.pluginConfigValues = make(map[string]string)
	}
	if ps.pluginConfigVersions == nil {
		ps.pluginConfigVersions = make(map[string]uint64)
	}
	ps.pluginConfigValues[slug] = value
	ps.pluginConfigVersions[slug]++
}

func (ps *PluginCommonService) pluginConfigVersionSnapshot() map[string]uint64 {
	ps.pluginConfigMu.Lock()
	defer ps.pluginConfigMu.Unlock()
	return maps.Clone(ps.pluginConfigVersions)
}

// Enabling a plugin makes its settings accessible before the first save.
// A configurable plugin can start its dependents only after ConfigReceiver
// succeeds. Plugins without a configuration interface need no stored row.
func (ps *PluginCommonService) configReady(p plugin.Base) bool {
	if _, configurable := p.(plugin.Config); !configurable {
		return true
	}
	slug := p.Info().SlugName
	ps.pluginConfigMu.Lock()
	defer ps.pluginConfigMu.Unlock()
	_, applied := ps.pluginConfigValues[slug]
	return applied
}

// An empty slug registers all enabled dependents once at startup.
func (ps *PluginCommonService) registerPluginConfigDependents(ctx context.Context, pluginSlugName string) {
	_ = plugin.CallSearch(func(search plugin.Search) error {
		if pluginSlugName == "" || search.Info().SlugName == pluginSlugName {
			ps.registerSearchSyncer(search)
		}
		return nil
	})
	_ = plugin.CallVectorSearch(func(vs plugin.VectorSearch) error {
		if pluginSlugName == "" || vs.Info().SlugName == pluginSlugName {
			ps.registerVectorSyncer(vs)
		}
		return nil
	})
	_ = plugin.CallImporter(func(importer plugin.Importer) error {
		if pluginSlugName == "" || importer.Info().SlugName == pluginSlugName {
			importer.RegisterImporterFunc(ctx, ps.importerService.NewImporterFunc())
		}
		return nil
	})
}

// registerSearchSyncer removes historical restricted documents before asking a
// plugin to rebuild its index. The result path independently rechecks database
// visibility, so this background cleanup cannot reopen the disclosure.
func (ps *PluginCommonService) registerSearchSyncer(search plugin.Search) {
	go func() {
		ctx := context.Background()
		if err := search_sync.RemoveRestrictedContents(ctx, ps.data, search); err != nil {
			log.Errorf("remove restricted search content for %s failed: %v", search.Info().SlugName, err)
		}
		search.RegisterSyncer(ctx, search_sync.NewPluginSyncer(ps.data))
	}()
}

// registerVectorSyncer removes historical restricted documents before asking a
// plugin to rebuild its index. This can involve remote vector-store calls, so it
// must not block startup or a plugin configuration request.
func (ps *PluginCommonService) registerVectorSyncer(vs plugin.VectorSearch) {
	go func() {
		ctx := context.Background()
		if err := vector_sync.RemoveRestrictedContents(ctx, ps.data, vs); err != nil {
			log.Errorf("remove restricted vector content for %s failed: %v", vs.Info().SlugName, err)
		}
		vs.RegisterSyncer(ctx, vector_search_sync.NewPluginSyncer(ps.data))
	}()
}

// UpdatePluginUserConfig update plugin config
func (ps *PluginCommonService) UpdatePluginUserConfig(ctx context.Context, req *schema.UpdateUserPluginConfigReq) (err error) {
	configValue, _ := json.Marshal(req.ConfigFields)
	err = ps.pluginUserConfigRepo.SaveUserPluginConfig(ctx, req.UserID, req.PluginSlugName, string(configValue))
	if err != nil {
		return err
	}
	return nil
}

// GetUserPluginConfig get user plugin config
func (ps *PluginCommonService) GetUserPluginConfig(ctx context.Context, req *schema.GetUserPluginConfigReq) (
	configValue string, err error) {
	pluginUserConfig, exist, err := ps.pluginUserConfigRepo.GetPluginUserConfig(ctx, req.UserID, req.PluginSlugName)
	if err != nil {
		return "", err
	}
	if !exist {
		return "", nil
	}
	return pluginUserConfig.Value, nil
}

func (ps *PluginCommonService) initPluginData() {
	plugin.StatusManager.SetConfigReadyFunc(ps.configReady)
	_ = plugin.CallKVStorage(func(k plugin.KVStorage) error {
		k.SetOperator(plugin.NewKVOperator(
			ps.data.DB,
			ps.data.Cache,
			k.Info().SlugName,
		))
		return nil
	})

	// Load the initial snapshot without triggering per-plugin activation.
	// Start syncers only after every configuration has been loaded.
	ctx := context.Background()
	if _, err := ps.loadPluginStatus(ctx); err != nil {
		log.Error(err)
	}
	if err := ps.refreshPluginConfigs(ctx, true, false); err != nil {
		log.Error(err)
	}
	// The selected cache is fixed for this process lifetime. Enabling or disabling
	// a cache plugin through status refresh requires a restart to take effect.
	_ = plugin.CallCache(func(cache plugin.Cache) error {
		if !ps.configReady(cache) {
			log.Warnf("cache plugin %s has no applied configuration, keeping the existing cache until restart", cache.Info().SlugName)
			return nil
		}
		ps.data.Cache = &synchronizedPluginCache{
			delegate: cache,
			lock:     pluginconfig.LockFor(cache.Info().SlugName),
		}
		return nil
	})

	ps.registerPluginConfigDependents(ctx, "")
}

func (ps *PluginCommonService) initPluginUserConfig() {
	plugin.RegisterGetPluginUserConfigFunc(func(userID, pluginSlugName string) []byte {
		pluginUserConfig, exist, err := ps.pluginUserConfigRepo.GetPluginUserConfig(context.Background(), userID, pluginSlugName)
		if err != nil {
			log.Error(err)
			return nil
		}
		if !exist {
			return nil
		}
		return []byte(pluginUserConfig.Value)
	})

	// init plugin user config data
	go func() {
		page, pageSize := 1, 1000
		for {
			userConfigs, _, err := ps.pluginUserConfigRepo.GetPluginUserConfigPage(context.Background(), page, pageSize)
			if err != nil {
				log.Error(err)
				return
			}
			if len(userConfigs) == 0 {
				return
			}
			for _, userConfig := range userConfigs {
				err := plugin.CallUserConfig(func(fn plugin.UserConfig) error {
					if fn.Info().SlugName == userConfig.PluginSlugName {
						return fn.UserConfigReceiver(userConfig.UserID, []byte(userConfig.Value))
					}
					return nil
				})
				if err != nil {
					log.Errorf("parse plugin user config failed: %s %v", userConfig.PluginSlugName, err)
				}
			}
			page++
		}
	}()
}

// synchronizedPluginCache prevents a plugin config receiver from racing with
// cache operations made through the application data cache. Other plugin APIs
// remain responsible for their own config/runtime synchronization.
type synchronizedPluginCache struct {
	delegate pacmancache.Cache
	lock     *sync.RWMutex
}

func (c *synchronizedPluginCache) GetString(ctx context.Context, key string) (string, bool, error) {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.delegate.GetString(ctx, key)
}

func (c *synchronizedPluginCache) SetString(ctx context.Context, key, value string, ttl time.Duration) error {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.delegate.SetString(ctx, key, value, ttl)
}

func (c *synchronizedPluginCache) GetInt64(ctx context.Context, key string) (int64, bool, error) {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.delegate.GetInt64(ctx, key)
}

func (c *synchronizedPluginCache) SetInt64(ctx context.Context, key string, value int64, ttl time.Duration) error {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.delegate.SetInt64(ctx, key, value, ttl)
}

func (c *synchronizedPluginCache) Increase(ctx context.Context, key string, value int64) (int64, error) {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.delegate.Increase(ctx, key, value)
}

func (c *synchronizedPluginCache) Decrease(ctx context.Context, key string, value int64) (int64, error) {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.delegate.Decrease(ctx, key, value)
}

func (c *synchronizedPluginCache) Del(ctx context.Context, key string) error {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.delegate.Del(ctx, key)
}

func (c *synchronizedPluginCache) Flush(ctx context.Context) error {
	c.lock.RLock()
	defer c.lock.RUnlock()
	return c.delegate.Flush(ctx)
}

func (ps *PluginCommonService) startPluginConfigRefresh() {
	ticker := time.NewTicker(pluginConfigRefreshInterval)
	go func() {
		defer ticker.Stop()
		for range ticker.C {
			if err := ps.refreshPluginConfigs(context.Background(), false, true); err != nil {
				log.Error(err)
			}
		}
	}()
}

func (ps *PluginCommonService) refreshPluginStatus(ctx context.Context) {
	ps.pluginStatusMu.RLock()
	fresh := time.Now().Before(ps.pluginStatusExpires)
	ps.pluginStatusMu.RUnlock()
	if fresh {
		return
	}

	ps.pluginStatusMu.Lock()
	// Another check or local update may have refreshed the whole snapshot while
	// this caller waited. Serialize the DB read and application with local
	// updates so an older refresh can never overwrite a successful update.
	if time.Now().Before(ps.pluginStatusExpires) {
		ps.pluginStatusMu.Unlock()
		return
	}

	previousJSON, err := plugin.StatusManager.MarshalJSON()
	if err != nil {
		ps.pluginStatusMu.Unlock()
		log.Error(err)
		return
	}
	updatedJSON, err := ps.loadPluginStatus(ctx)
	if err != nil {
		ps.pluginStatusMu.Unlock()
		log.Error(err)
		return
	}
	activatedPlugins, err := newlyEnabledPluginNames(previousJSON, updatedJSON)
	ps.pluginStatusMu.Unlock()
	if err != nil {
		log.Error(err)
		return
	}
	for _, slugName := range activatedPlugins {
		ps.applyPluginActivation(ctx, slugName)
	}
}

// loadPluginStatus runs during startup or with pluginStatusMu held.
// Back off for one TTL on failure while retaining the last good snapshot.
func (ps *PluginCommonService) loadPluginStatus(ctx context.Context) ([]byte, error) {
	status, err := ps.configService.GetStringValueFromDB(ctx, constant.PluginStatus)
	ps.pluginStatusExpires = time.Now().Add(pluginStatusTTL)
	if err != nil {
		return nil, err
	}
	snapshot := []byte(status)
	return snapshot, plugin.StatusManager.UnmarshalJSON(snapshot)
}

func (ps *PluginCommonService) applyStoredPluginConfigLocked(cfg *entity.PluginConfig) (bool, error) {
	// Some receivers ignore JSON decoding errors and return success.
	if !json.Valid([]byte(cfg.Value)) {
		return false, fmt.Errorf("invalid plugin configuration JSON")
	}
	applied := false
	err := plugin.CallConfig(func(fn plugin.Config) error {
		if fn.Info().SlugName != cfg.PluginSlugName {
			return nil
		}
		if err := fn.ConfigReceiver([]byte(cfg.Value)); err != nil {
			ps.invalidatePluginConfig(cfg.PluginSlugName)
			return err
		}
		ps.recordPluginConfig(cfg.PluginSlugName, cfg.Value)
		applied = true
		return nil
	})
	return applied, err
}

func (ps *PluginCommonService) refreshPluginConfigs(ctx context.Context, force, registerDependents bool) error {
	versionsAtRead := ps.pluginConfigVersionSnapshot()
	// Resolve expired status before applying configs. Activation loads its own
	// config and advances its version, so the same tick must not apply it again.
	if registerDependents && !force {
		plugin.StatusManager.Refresh()
	}
	pluginConfigs, err := ps.pluginConfigRepo.GetPluginConfigAll(ctx)
	if err != nil {
		return err
	}

	changedPlugins := make([]string, 0, len(pluginConfigs))
	for _, pluginConfig := range pluginConfigs {
		configLock := pluginconfig.LockFor(pluginConfig.PluginSlugName)
		configLock.Lock()

		ps.pluginConfigMu.Lock()
		version := ps.pluginConfigVersions[pluginConfig.PluginSlugName]
		currentValue, loaded := ps.pluginConfigValues[pluginConfig.PluginSlugName]
		ps.pluginConfigMu.Unlock()
		if version != versionsAtRead[pluginConfig.PluginSlugName] {
			configLock.Unlock()
			continue
		}
		if !force && loaded && currentValue == pluginConfig.Value {
			configLock.Unlock()
			continue
		}

		applied, err := ps.applyStoredPluginConfigLocked(pluginConfig)
		configLock.Unlock()
		if err != nil {
			log.Errorf("parse plugin config failed: %s %v", pluginConfig.PluginSlugName, err)
			continue
		}
		if applied {
			changedPlugins = append(changedPlugins, pluginConfig.PluginSlugName)
		}
	}
	if registerDependents {
		for _, pluginSlugName := range changedPlugins {
			ps.registerPluginConfigDependents(ctx, pluginSlugName)
		}
	}
	return nil
}
