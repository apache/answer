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
	"sync"
	"time"

	"github.com/apache/answer/internal/base/data"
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
	pluginConfigLocks    map[string]*sync.RWMutex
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
		pluginConfigLocks:    make(map[string]*sync.RWMutex),
		pluginConfigValues:   make(map[string]string),
		pluginConfigVersions: make(map[string]uint64),
	}
	p.initPluginData()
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

func (ps *PluginCommonService) invalidatePluginConfig(pluginSlugName string) {
	configLock := ps.pluginConfigLock(pluginSlugName)
	configLock.Lock()
	ps.invalidatePluginConfigLocked(pluginSlugName)
	configLock.Unlock()
}

func (ps *PluginCommonService) invalidatePluginConfigLocked(pluginSlugName string) {
	ps.pluginConfigMu.Lock()
	delete(ps.pluginConfigValues, pluginSlugName)
	if ps.pluginConfigVersions == nil {
		ps.pluginConfigVersions = make(map[string]uint64)
	}
	ps.pluginConfigVersions[pluginSlugName]++
	ps.pluginConfigMu.Unlock()
}

func (ps *PluginCommonService) applyPluginActivation(ctx context.Context, pluginSlugName string) {
	configLock := ps.pluginConfigLock(pluginSlugName)
	if !configLock.TryLock() {
		// A plugin's ConfigReceiver can call StatusManager.IsEnabled. If that
		// check discovers a remote activation, wait until the current config
		// callback releases this lock before applying the activation. Doing so
		// asynchronously prevents the callback from waiting on its own lock.
		go func() {
			configLock.Lock()
			ps.invalidatePluginConfigLocked(pluginSlugName)
			configLock.Unlock()
			ps.finishPluginActivation(ctx, pluginSlugName)
		}()
		return
	}
	ps.invalidatePluginConfigLocked(pluginSlugName)
	configLock.Unlock()
	ps.finishPluginActivation(ctx, pluginSlugName)
}

func (ps *PluginCommonService) finishPluginActivation(ctx context.Context, pluginSlugName string) {
	if ps.pluginConfigRepo != nil {
		if err := ps.refreshPluginConfigs(ctx, false, false); err != nil {
			log.Errorf("refresh plugin config after activation failed: %s %v", pluginSlugName, err)
		}
	}
	ps.registerPluginConfigDependents(ctx, pluginSlugName)
}

// UpdatePluginConfig update plugin config
func (ps *PluginCommonService) UpdatePluginConfig(ctx context.Context, req *schema.UpdatePluginConfigReq) (err error) {
	configValue, err := json.Marshal(req.ConfigFields)
	if err != nil {
		return errors.InternalServer(reason.UnknownError).WithError(err)
	}

	configLock := ps.pluginConfigLock(req.PluginSlugName)
	configLock.Lock()
	err = plugin.CallConfig(func(fn plugin.Config) error {
		if fn.Info().SlugName == req.PluginSlugName {
			return fn.ConfigReceiver(configValue)
		}
		return nil
	})
	if err != nil {
		configLock.Unlock()
		return err
	}

	err = ps.pluginConfigRepo.SavePluginConfig(ctx, req.PluginSlugName, string(configValue))
	if err != nil {
		configLock.Unlock()
		return err
	}
	ps.pluginConfigMu.Lock()
	if ps.pluginConfigValues == nil {
		ps.pluginConfigValues = make(map[string]string)
	}
	if ps.pluginConfigVersions == nil {
		ps.pluginConfigVersions = make(map[string]uint64)
	}
	ps.pluginConfigValues[req.PluginSlugName] = string(configValue)
	ps.pluginConfigVersions[req.PluginSlugName]++
	ps.pluginConfigMu.Unlock()
	configLock.Unlock()

	ps.registerPluginConfigDependents(ctx, req.PluginSlugName)
	return nil
}

func (ps *PluginCommonService) pluginConfigLock(pluginSlugName string) *sync.RWMutex {
	ps.pluginConfigMu.Lock()
	defer ps.pluginConfigMu.Unlock()
	if ps.pluginConfigLocks == nil {
		ps.pluginConfigLocks = make(map[string]*sync.RWMutex)
	}
	configLock := ps.pluginConfigLocks[pluginSlugName]
	if configLock == nil {
		configLock = &sync.RWMutex{}
		ps.pluginConfigLocks[pluginSlugName] = configLock
	}
	return configLock
}

func (ps *PluginCommonService) pluginConfigVersionSnapshot() map[string]uint64 {
	ps.pluginConfigMu.Lock()
	defer ps.pluginConfigMu.Unlock()
	versions := make(map[string]uint64, len(ps.pluginConfigVersions))
	for pluginSlugName, version := range ps.pluginConfigVersions {
		versions[pluginSlugName] = version
	}
	return versions
}

func (ps *PluginCommonService) registerPluginConfigDependents(ctx context.Context, pluginSlugName string) {
	_ = plugin.CallSearch(func(search plugin.Search) error {
		if search.Info().SlugName == pluginSlugName {
			ps.registerSearchSyncer(search)
		}
		return nil
	})
	_ = plugin.CallVectorSearch(func(vs plugin.VectorSearch) error {
		if vs.Info().SlugName == pluginSlugName {
			ps.registerVectorSyncer(vs)
		}
		return nil
	})
	_ = plugin.CallImporter(func(importer plugin.Importer) error {
		importer.RegisterImporterFunc(ctx, ps.importerService.NewImporterFunc())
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
	_ = plugin.CallKVStorage(func(k plugin.KVStorage) error {
		k.SetOperator(plugin.NewKVOperator(
			ps.data.DB,
			ps.data.Cache,
			k.Info().SlugName,
		))
		return nil
	})

	ps.refreshPluginStatus(context.Background())
	if err := ps.refreshPluginConfigs(context.Background(), true, false); err != nil {
		log.Error(err)
	}
	// The selected cache is fixed for this process lifetime. Enabling or disabling
	// a cache plugin through status refresh requires a restart to take effect.
	_ = plugin.CallCache(func(cache plugin.Cache) error {
		ps.data.Cache = &synchronizedPluginCache{
			delegate: cache,
			lock:     ps.pluginConfigLock(cache.Info().SlugName),
		}
		return nil
	})

	// Register search syncers after plugin configuration is loaded.
	_ = plugin.CallSearch(func(search plugin.Search) error {
		ps.registerSearchSyncer(search)
		return nil
	})

	// register syncer for vector search plugins on startup
	_ = plugin.CallVectorSearch(func(vs plugin.VectorSearch) error {
		vs.RegisterSyncer(context.Background(), vector_search_sync.NewPluginSyncer(ps.data))
		return nil
	})

	// init plugin user config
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

	pluginStatus, err := ps.configService.GetStringValueFromDB(ctx, constant.PluginStatus)
	if err != nil {
		ps.pluginStatusExpires = time.Now().Add(pluginStatusTTL)
		ps.pluginStatusMu.Unlock()
		log.Error(err)
		return
	}
	previousJSON, err := plugin.StatusManager.MarshalJSON()
	if err != nil {
		ps.pluginStatusExpires = time.Now().Add(pluginStatusTTL)
		ps.pluginStatusMu.Unlock()
		log.Error(err)
		return
	}
	updatedJSON := []byte(pluginStatus)
	if err := plugin.StatusManager.UnmarshalJSON(updatedJSON); err != nil {
		ps.pluginStatusExpires = time.Now().Add(pluginStatusTTL)
		ps.pluginStatusMu.Unlock()
		log.Error(err)
		return
	}
	ps.pluginStatusExpires = time.Now().Add(pluginStatusTTL)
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

func (ps *PluginCommonService) refreshPluginConfigs(ctx context.Context, force, registerDependents bool) error {
	versionsAtRead := ps.pluginConfigVersionSnapshot()
	pluginConfigs, err := ps.pluginConfigRepo.GetPluginConfigAll(ctx)
	if err != nil {
		return err
	}
	ps.pluginConfigMu.Lock()
	if ps.pluginConfigValues == nil {
		ps.pluginConfigValues = make(map[string]string)
	}
	if ps.pluginConfigVersions == nil {
		ps.pluginConfigVersions = make(map[string]uint64)
	}
	ps.pluginConfigMu.Unlock()

	changedPlugins := make([]string, 0, len(pluginConfigs))
	for _, pluginConfig := range pluginConfigs {
		configLock := ps.pluginConfigLock(pluginConfig.PluginSlugName)
		configLock.Lock()

		ps.pluginConfigMu.Lock()
		version := ps.pluginConfigVersions[pluginConfig.PluginSlugName]
		currentValue := ps.pluginConfigValues[pluginConfig.PluginSlugName]
		ps.pluginConfigMu.Unlock()
		if version != versionsAtRead[pluginConfig.PluginSlugName] {
			configLock.Unlock()
			continue
		}
		if !force && currentValue == pluginConfig.Value {
			configLock.Unlock()
			continue
		}

		applied := false
		err := plugin.CallConfig(func(fn plugin.Config) error {
			if fn.Info().SlugName != pluginConfig.PluginSlugName {
				return nil
			}
			applied = true
			return fn.ConfigReceiver([]byte(pluginConfig.Value))
		})
		if err != nil {
			log.Errorf("parse plugin config failed: %s %v", pluginConfig.PluginSlugName, err)
			configLock.Unlock()
			continue
		}
		if applied {
			ps.pluginConfigMu.Lock()
			ps.pluginConfigValues[pluginConfig.PluginSlugName] = pluginConfig.Value
			ps.pluginConfigVersions[pluginConfig.PluginSlugName]++
			ps.pluginConfigMu.Unlock()
			changedPlugins = append(changedPlugins, pluginConfig.PluginSlugName)
		}
		configLock.Unlock()
	}
	if registerDependents {
		for _, pluginSlugName := range changedPlugins {
			ps.registerPluginConfigDependents(ctx, pluginSlugName)
		}
	}
	return nil
}
