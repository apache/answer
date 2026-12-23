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
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/apache/answer/internal/base/constant"
	basedata "github.com/apache/answer/internal/base/data"
	"github.com/apache/answer/internal/base/pluginconfig"
	"github.com/apache/answer/internal/entity"
	configRepo "github.com/apache/answer/internal/repo/config"
	"github.com/apache/answer/internal/schema"
	configService "github.com/apache/answer/internal/service/config"
	"github.com/apache/answer/plugin"
	"github.com/segmentfault/pacman/contrib/cache/memory"
	"github.com/stretchr/testify/require"
)

func TestUpdatePluginStatusMergesConcurrentReplicaChanges(t *testing.T) {
	baseService, db := newPluginCommonTestService(t, &pluginCommonTestConfigRepo{})
	defer func() {
		if err := db.DB.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	}()
	if _, err := baseService.configService.GetStringValue(context.Background(), constant.PluginStatus); err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	results := make(chan error, 2)
	for _, slugName := range []string{"replica-a-plugin", "replica-b-plugin"} {
		replicaService := &PluginCommonService{configService: baseService.configService}
		go func(slugName string, service *PluginCommonService) {
			<-start
			results <- service.UpdatePluginStatus(context.Background(), slugName, true)
		}(slugName, replicaService)
	}
	close(start)
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}

	stored, err := baseService.configService.GetStringValueFromDB(context.Background(), constant.PluginStatus)
	if err != nil {
		t.Fatal(err)
	}
	statuses := make(map[string]bool)
	if err := json.Unmarshal([]byte(stored), &statuses); err != nil {
		t.Fatal(err)
	}
	if !statuses["replica-a-plugin"] || !statuses["replica-b-plugin"] {
		t.Fatalf("status map lost a concurrent update: %s", stored)
	}
	cached, err := baseService.configService.GetStringValue(context.Background(), constant.PluginStatus)
	if err != nil {
		t.Fatal(err)
	}
	if cached != stored {
		t.Fatalf("cached status = %s, want latest database value %s", cached, stored)
	}
}

func TestRefreshPluginStatusAndConfigFromDatabase(t *testing.T) {
	registerPluginCommonConfigTestPlugin(t)
	pluginCommonConfigTestInstance.syncerRegistrations.Store(0)
	oldStatus, err := plugin.StatusManager.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = plugin.StatusManager.UnmarshalJSON(oldStatus) })

	repo := &pluginCommonTestConfigRepo{configs: map[string]string{
		pluginCommonConfigTestSlug: `{"value":"old"}`,
	}}
	service, db := newPluginCommonTestService(t, repo)
	defer func() {
		if err := db.DB.Close(); err != nil {
			t.Errorf("close test database: %v", err)
		}
	}()

	ctx := context.Background()
	if err := plugin.StatusManager.UnmarshalJSON([]byte(`{"plugin-common-config-refresh-test":false}`)); err != nil {
		t.Fatal(err)
	}
	if err := service.refreshPluginConfigs(ctx, true, false); err != nil {
		t.Fatal(err)
	}
	if got := pluginCommonConfigTestInstance.configValue(); got != `{"value":"old"}` {
		t.Fatalf("initial plugin config = %s, want old config", got)
	}

	if err := service.configService.UpdateConfig(ctx, constant.PluginStatus,
		`{"plugin-common-config-refresh-test":true}`); err != nil {
		t.Fatal(err)
	}
	repo.set(pluginCommonConfigTestSlug, `{"value":"new"}`)

	service.refreshPluginStatus(ctx)
	if err := service.refreshPluginConfigs(ctx, false, false); err != nil {
		t.Fatal(err)
	}
	if !plugin.StatusManager.IsEnabled(pluginCommonConfigTestSlug) {
		t.Fatal("plugin status was not refreshed from the database")
	}
	if got := pluginCommonConfigTestInstance.configValue(); got != `{"value":"new"}` {
		t.Fatalf("refreshed plugin config = %s, want new config", got)
	}
	waitForPluginSyncerRegistrations(t, 1)
}

func newPluginCommonTestService(
	t *testing.T,
	pluginConfigRepo PluginConfigRepo,
) (*PluginCommonService, *basedata.Data) {
	t.Helper()

	db, err := basedata.NewDB(false, &basedata.Database{Driver: "sqlite", Connection: ":memory:"})
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	data := &basedata.Data{DB: db, Cache: memory.NewCache()}
	if err := db.Sync(new(entity.Config)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Insert(&entity.Config{Key: constant.PluginStatus, Value: `{}`}); err != nil {
		t.Fatal(err)
	}

	repo := configRepo.NewConfigRepo(data)
	service := &PluginCommonService{
		configService:      configService.NewConfigService(repo),
		pluginConfigRepo:   pluginConfigRepo,
		pluginConfigValues: make(map[string]string),
	}
	return service, data
}

const pluginCommonConfigTestSlug = "plugin-common-config-refresh-test"

var (
	pluginCommonConfigTestOnce     sync.Once
	pluginCommonConfigTestInstance = &pluginCommonTestConfigPlugin{}
)

func registerPluginCommonConfigTestPlugin(t *testing.T) {
	t.Helper()
	pluginCommonConfigTestOnce.Do(func() {
		plugin.Register(pluginCommonConfigTestInstance)
	})
}

type pluginCommonTestConfigPlugin struct {
	mu                  sync.Mutex
	value               string
	skipWhileDisabled   bool
	configCalls         atomic.Int64
	syncerRegistrations atomic.Int64
}

func (p *pluginCommonTestConfigPlugin) Info() plugin.Info {
	return plugin.Info{SlugName: pluginCommonConfigTestSlug}
}

func (p *pluginCommonTestConfigPlugin) ConfigFields() []plugin.ConfigField { return nil }

func (p *pluginCommonTestConfigPlugin) ConfigReceiver(config []byte) error {
	p.configCalls.Add(1)
	if p.skipWhileDisabled && !plugin.StatusManager.IsEnabled(pluginCommonConfigTestSlug) {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.value = string(config)
	return nil
}

func (p *pluginCommonTestConfigPlugin) Description() plugin.VectorSearchDesc {
	return plugin.VectorSearchDesc{}
}

func (p *pluginCommonTestConfigPlugin) RegisterSyncer(context.Context, plugin.VectorSearchSyncer) {
	p.syncerRegistrations.Add(1)
}

func (p *pluginCommonTestConfigPlugin) SearchSimilar(context.Context, string, int) ([]plugin.VectorSearchResult, error) {
	return []plugin.VectorSearchResult{{ObjectID: p.value}}, nil
}

func (p *pluginCommonTestConfigPlugin) UpdateContent(context.Context, *plugin.VectorSearchContent) error {
	return nil
}

func (p *pluginCommonTestConfigPlugin) DeleteContent(context.Context, string) error { return nil }

func (p *pluginCommonTestConfigPlugin) GetString(context.Context, string) (string, bool, error) {
	// Deliberately do not take p.mu: the shared cache/config lock must protect
	// this read just as it protects real cache plugin operations.
	return p.value, true, nil
}

func (p *pluginCommonTestConfigPlugin) SetString(context.Context, string, string, time.Duration) error {
	return nil
}

func (p *pluginCommonTestConfigPlugin) GetInt64(context.Context, string) (int64, bool, error) {
	return 0, false, nil
}

func (p *pluginCommonTestConfigPlugin) SetInt64(context.Context, string, int64, time.Duration) error {
	return nil
}

func (p *pluginCommonTestConfigPlugin) Increase(context.Context, string, int64) (int64, error) {
	return 0, nil
}

func (p *pluginCommonTestConfigPlugin) Decrease(context.Context, string, int64) (int64, error) {
	return 0, nil
}

func (p *pluginCommonTestConfigPlugin) Del(context.Context, string) error { return nil }

func (p *pluginCommonTestConfigPlugin) Flush(context.Context) error { return nil }

func (p *pluginCommonTestConfigPlugin) configValue() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.value
}

type pluginCommonTestConfigRepo struct {
	mu        sync.RWMutex
	configs   map[string]string
	readError error
	saveError error
	afterRead func()
}

func (r *pluginCommonTestConfigRepo) SavePluginConfig(
	_ context.Context, slugName, value string,
) error {
	if r.saveError != nil {
		return r.saveError
	}
	r.set(slugName, value)
	return nil
}

func (r *pluginCommonTestConfigRepo) GetPluginConfig(_ context.Context, slug string) (*entity.PluginConfig, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	value, ok := r.configs[slug]
	if r.readError != nil || !ok {
		return nil, r.readError
	}
	return &entity.PluginConfig{PluginSlugName: slug, Value: value}, nil
}

func (r *pluginCommonTestConfigRepo) GetPluginConfigAll(
	context.Context,
) ([]*entity.PluginConfig, error) {
	r.mu.RLock()
	configs := make([]*entity.PluginConfig, 0, len(r.configs))
	for slugName, value := range r.configs {
		configs = append(configs, &entity.PluginConfig{PluginSlugName: slugName, Value: value})
	}
	r.mu.RUnlock()
	if r.afterRead != nil {
		r.afterRead()
	}
	return configs, r.readError
}

func (r *pluginCommonTestConfigRepo) set(slugName, value string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.configs == nil {
		r.configs = make(map[string]string)
	}
	r.configs[slugName] = value
}

func TestPluginStatusSnapshotTTL(t *testing.T) {
	service, repo := newPluginStatusSnapshotTestService(t)
	ctx := context.Background()
	setStoredPluginStatus(t, repo, `{"first":true,"second":true}`)

	// Startup loads the entire snapshot before any normal plugin check.
	service.refreshPluginStatus(ctx)
	setStoredPluginStatus(t, repo, `{"first":false,"third":true}`)
	if !plugin.StatusManager.IsEnabled("first") || !plugin.StatusManager.IsEnabled("second") {
		t.Fatal("checks before expiry did not use the startup snapshot")
	}
	if got := repo.reads.Load(); got != 1 {
		t.Fatalf("database reads before expiry = %d, want 1", got)
	}

	expirePluginStatusSnapshot(service)
	if plugin.StatusManager.IsEnabled("first") || plugin.StatusManager.IsEnabled("second") ||
		!plugin.StatusManager.IsEnabled("third") {
		t.Fatal("first check after expiry did not replace the whole snapshot")
	}
	if got := repo.reads.Load(); got != 2 {
		t.Fatalf("database reads after expiry = %d, want 2", got)
	}
}

func TestPluginStatusSnapshotCoalescesExpiredChecks(t *testing.T) {
	_, repo := newPluginStatusSnapshotTestService(t)
	setStoredPluginStatus(t, repo, `{"enabled":true}`)
	readStarted, releaseRead := make(chan struct{}), make(chan struct{})
	repo.afterRead = func() {
		close(readStarted)
		<-releaseRead
	}

	var checks sync.WaitGroup
	for range 32 {
		checks.Go(func() {
			if !plugin.StatusManager.IsEnabled("enabled") {
				t.Error("expired check did not see the refreshed status")
			}
		})
	}
	<-readStarted
	close(releaseRead)
	checks.Wait()
	if got := repo.reads.Load(); got != 1 {
		t.Fatalf("database reads for concurrent expired checks = %d, want 1", got)
	}
}

func TestPluginStatusSnapshotKeepsLastGoodValueOnFailure(t *testing.T) {
	for _, failure := range []string{"database", "invalid JSON"} {
		t.Run(failure, func(t *testing.T) {
			service, repo := newPluginStatusSnapshotTestService(t)
			if err := service.UpdatePluginStatus(context.Background(), "enabled", true); err != nil {
				t.Fatal(err)
			}
			if failure == "database" {
				repo.failRead.Store(true)
			} else {
				setStoredPluginStatus(t, repo, `{`)
			}
			expirePluginStatusSnapshot(service)
			reads := repo.reads.Load()
			for range 10 {
				if !plugin.StatusManager.IsEnabled("enabled") {
					t.Fatal("failed refresh overwrote a successful local update")
				}
			}
			if got := repo.reads.Load() - reads; got != 1 {
				t.Fatalf("database reads during failed refresh = %d, want 1", got)
			}

			repo.failRead.Store(false)
			setStoredPluginStatus(t, repo, `{"enabled":false}`)
			expirePluginStatusSnapshot(service)
			if plugin.StatusManager.IsEnabled("enabled") {
				t.Fatal("refresh did not recover after the failure")
			}
		})
	}
}

func TestPluginStatusSnapshotSerializesRefreshWithLocalUpdate(t *testing.T) {
	service, repo := newPluginStatusSnapshotTestService(t)
	setStoredPluginStatus(t, repo, `{"enabled":false}`)
	readStarted, releaseRead := make(chan struct{}), make(chan struct{})
	var firstRead sync.Once
	repo.afterRead = func() {
		firstRead.Do(func() {
			close(readStarted)
			<-releaseRead
		})
	}
	refreshDone := make(chan struct{})
	go func() {
		service.refreshPluginStatus(context.Background())
		close(refreshDone)
	}()
	<-readStarted
	updateStarted, updateDone := make(chan struct{}), make(chan error, 1)
	go func() {
		close(updateStarted)
		updateDone <- service.UpdatePluginStatus(context.Background(), "enabled", true)
	}()
	<-updateStarted
	close(releaseRead)
	<-refreshDone
	if err := <-updateDone; err != nil {
		t.Fatal(err)
	}
	reads := repo.reads.Load()
	if !plugin.StatusManager.IsEnabled("enabled") {
		t.Fatal("older refresh overwrote a successful local update")
	}
	if got := repo.reads.Load(); got != reads {
		t.Fatal("successful local update did not renew the snapshot TTL")
	}
}

func newPluginStatusSnapshotTestService(t *testing.T) (*PluginCommonService, *pluginStatusSnapshotTestRepo) {
	t.Helper()
	oldStatus, err := plugin.StatusManager.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	service, data := newPluginCommonTestService(t, &pluginCommonTestConfigRepo{})
	repo := &pluginStatusSnapshotTestRepo{ConfigRepo: configRepo.NewConfigRepo(data)}
	service.configService = configService.NewConfigService(repo)
	plugin.StatusManager.SetRefreshFunc(func() { service.refreshPluginStatus(context.Background()) })
	t.Cleanup(func() {
		plugin.StatusManager.SetRefreshFunc(nil)
		plugin.StatusManager.SetConfigReadyFunc(nil)
		if err := plugin.StatusManager.UnmarshalJSON(oldStatus); err != nil {
			t.Error(err)
		}
		if err := data.DB.Close(); err != nil {
			t.Error(err)
		}
	})
	return service, repo
}

func expirePluginStatusSnapshot(service *PluginCommonService) {
	service.pluginStatusMu.Lock()
	service.pluginStatusExpires = time.Time{}
	service.pluginStatusMu.Unlock()
}

func setStoredPluginStatus(t *testing.T, repo *pluginStatusSnapshotTestRepo, value string) {
	t.Helper()
	if err := repo.UpdateConfig(context.Background(), constant.PluginStatus, value); err != nil {
		t.Fatal(err)
	}
}

type pluginStatusSnapshotTestRepo struct {
	configService.ConfigRepo
	reads     atomic.Int64
	failRead  atomic.Bool
	afterRead func()
}

func (r *pluginStatusSnapshotTestRepo) GetConfigByKey(context.Context, string) (*entity.Config, error) {
	return nil, fmt.Errorf("status refresh must bypass the config cache")
}

func (r *pluginStatusSnapshotTestRepo) GetConfigByKeyFromDB(ctx context.Context, key string) (*entity.Config, error) {
	r.reads.Add(1)
	if r.failRead.Load() {
		return nil, fmt.Errorf("database unavailable")
	}
	value, err := r.ConfigRepo.GetConfigByKeyFromDB(ctx, key)
	if r.afterRead != nil {
		r.afterRead()
	}
	return value, err
}

func TestPluginConfigRefreshKeepsLocalUpdateOnFailure(t *testing.T) {
	registerPluginCommonConfigTestPlugin(t)
	repo := &pluginCommonTestConfigRepo{}
	service, data := newPluginCommonTestService(t, repo)
	t.Cleanup(func() {
		if err := data.DB.Close(); err != nil {
			t.Error(err)
		}
	})
	req := &schema.UpdatePluginConfigReq{
		PluginSlugName: pluginCommonConfigTestSlug,
		ConfigFields:   map[string]any{"value": "local"},
	}
	if err := service.UpdatePluginConfig(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	repo.readError = fmt.Errorf("database unavailable")
	if err := service.refreshPluginConfigs(context.Background(), false, false); err == nil {
		t.Fatal("expected refresh to fail")
	}
	if got := pluginCommonConfigTestInstance.configValue(); got != `{"value":"local"}` {
		t.Fatalf("failed refresh replaced local config with %s", got)
	}
	if got := service.pluginConfigValues[pluginCommonConfigTestSlug]; got != `{"value":"local"}` {
		t.Fatalf("failed refresh replaced applied config snapshot with %s", got)
	}
}

func TestPluginConfigRefreshSerializesWithLocalUpdate(t *testing.T) {
	registerPluginCommonConfigTestPlugin(t)
	repo := &pluginCommonTestConfigRepo{configs: map[string]string{
		pluginCommonConfigTestSlug: `{"value":"old"}`,
	}}
	service, data := newPluginCommonTestService(t, repo)
	t.Cleanup(func() {
		if err := data.DB.Close(); err != nil {
			t.Error(err)
		}
	})
	readStarted, releaseRead := make(chan struct{}), make(chan struct{})
	repo.afterRead = func() {
		close(readStarted)
		<-releaseRead
	}
	refreshDone := make(chan error, 1)
	go func() {
		refreshDone <- service.refreshPluginConfigs(context.Background(), false, false)
	}()
	<-readStarted
	updateStarted, updateDone := make(chan struct{}), make(chan error, 1)
	go func() {
		close(updateStarted)
		updateDone <- service.UpdatePluginConfig(context.Background(), &schema.UpdatePluginConfigReq{
			PluginSlugName: pluginCommonConfigTestSlug,
			ConfigFields:   map[string]any{"value": "local"},
		})
	}()
	<-updateStarted
	close(releaseRead)
	if err := <-refreshDone; err != nil {
		t.Fatal(err)
	}
	if err := <-updateDone; err != nil {
		t.Fatal(err)
	}
	if got := pluginCommonConfigTestInstance.configValue(); got != `{"value":"local"}` {
		t.Fatalf("older refresh replaced successful local update with %s", got)
	}
	if got := service.pluginConfigValues[pluginCommonConfigTestSlug]; got != `{"value":"local"}` {
		t.Fatalf("older refresh replaced applied config snapshot with %s", got)
	}
}

func TestPluginConfigRefreshDoesNotBlockUnrelatedUpdateDuringRead(t *testing.T) {
	repo := &pluginCommonTestConfigRepo{configs: map[string]string{"slow": `{"value":"remote"}`}}
	service, data := newPluginCommonTestService(t, repo)
	t.Cleanup(func() {
		if err := data.DB.Close(); err != nil {
			t.Error(err)
		}
	})
	readStarted, releaseRead := make(chan struct{}), make(chan struct{})
	repo.afterRead = func() {
		close(readStarted)
		<-releaseRead
	}
	refreshDone := make(chan error, 1)
	go func() {
		refreshDone <- service.refreshPluginConfigs(context.Background(), false, false)
	}()
	<-readStarted

	updateDone := make(chan error, 1)
	go func() {
		updateDone <- service.UpdatePluginConfig(context.Background(), &schema.UpdatePluginConfigReq{
			PluginSlugName: "unrelated",
			ConfigFields:   map[string]any{"value": "local"},
		})
	}()
	select {
	case err := <-updateDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		close(releaseRead)
		<-refreshDone
		t.Fatal("unrelated plugin update waited for the refresh database read")
	}

	close(releaseRead)
	if err := <-refreshDone; err != nil {
		t.Fatal(err)
	}
}

func TestPluginActivationReappliesConfigAndRegistersDependents(t *testing.T) {
	registerPluginCommonConfigTestPlugin(t)
	previousStatus, err := plugin.StatusManager.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	plugin.StatusManager.SetRefreshFunc(nil)
	pluginCommonConfigTestInstance.skipWhileDisabled = true
	t.Cleanup(func() {
		plugin.StatusManager.SetRefreshFunc(nil)
		if err := plugin.StatusManager.UnmarshalJSON(previousStatus); err != nil {
			t.Error(err)
		}
		pluginCommonConfigTestInstance.skipWhileDisabled = false
		pluginCommonConfigTestInstance.syncerRegistrations.Store(0)
	})

	for _, mode := range []string{"local update", "replica refresh"} {
		t.Run(mode, func(t *testing.T) {
			if err := plugin.StatusManager.UnmarshalJSON([]byte(`{"plugin-common-config-refresh-test":false}`)); err != nil {
				t.Fatal(err)
			}
			pluginCommonConfigTestInstance.mu.Lock()
			pluginCommonConfigTestInstance.value = ""
			pluginCommonConfigTestInstance.mu.Unlock()
			pluginCommonConfigTestInstance.syncerRegistrations.Store(0)

			repo := &pluginCommonTestConfigRepo{configs: map[string]string{
				pluginCommonConfigTestSlug: `{"value":"persisted"}`,
			}}
			service, data := newPluginCommonTestService(t, repo)
			t.Cleanup(func() {
				if err := data.DB.Close(); err != nil {
					t.Error(err)
				}
			})

			ctx := context.Background()
			if err := service.refreshPluginConfigs(ctx, true, false); err != nil {
				t.Fatal(err)
			}
			if got := pluginCommonConfigTestInstance.configValue(); got != "" {
				t.Fatalf("disabled plugin received config %q, want no initialization", got)
			}

			switch mode {
			case "local update":
				if err := service.UpdatePluginStatus(ctx, pluginCommonConfigTestSlug, true); err != nil {
					t.Fatal(err)
				}
			case "replica refresh":
				if err := service.configService.UpdateConfig(ctx, constant.PluginStatus,
					`{"plugin-common-config-refresh-test":true}`); err != nil {
					t.Fatal(err)
				}
				service.refreshPluginStatus(ctx)
			}

			if got := pluginCommonConfigTestInstance.configValue(); got != `{"value":"persisted"}` {
				t.Fatalf("enabled plugin config = %s, want persisted config", got)
			}
			waitForPluginSyncerRegistrations(t, 1)
		})
	}
}

func waitForPluginSyncerRegistrations(t *testing.T, want int64) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for pluginCommonConfigTestInstance.syncerRegistrations.Load() < want && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := pluginCommonConfigTestInstance.syncerRegistrations.Load(); got < want {
		t.Fatalf("vector search syncers registered = %d, want at least %d", got, want)
	}
}

func TestPluginConfigUpdateDoesNotDeadlockOnRemoteActivation(t *testing.T) {
	registerPluginCommonConfigTestPlugin(t)
	previousStatus, err := plugin.StatusManager.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	plugin.StatusManager.SetRefreshFunc(nil)
	pluginCommonConfigTestInstance.skipWhileDisabled = true
	pluginCommonConfigTestInstance.syncerRegistrations.Store(0)
	if err := plugin.StatusManager.UnmarshalJSON([]byte(`{"plugin-common-config-refresh-test":false}`)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		plugin.StatusManager.SetRefreshFunc(nil)
		if err := plugin.StatusManager.UnmarshalJSON(previousStatus); err != nil {
			t.Error(err)
		}
		pluginCommonConfigTestInstance.skipWhileDisabled = false
		pluginCommonConfigTestInstance.syncerRegistrations.Store(0)
	})

	repo := &pluginCommonTestConfigRepo{configs: map[string]string{
		pluginCommonConfigTestSlug: `{"value":"persisted"}`,
	}}
	service, data := newPluginCommonTestService(t, repo)
	t.Cleanup(func() {
		if err := data.DB.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx := context.Background()
	if err := service.configService.UpdateConfig(ctx, constant.PluginStatus,
		`{"plugin-common-config-refresh-test":true}`); err != nil {
		t.Fatal(err)
	}
	plugin.StatusManager.SetRefreshFunc(func() { service.refreshPluginStatus(ctx) })
	expirePluginStatusSnapshot(service)

	updated := make(chan error, 1)
	go func() {
		updated <- service.UpdatePluginConfig(ctx, &schema.UpdatePluginConfigReq{
			PluginSlugName: pluginCommonConfigTestSlug,
			ConfigFields:   map[string]any{"value": "local"},
		})
	}()
	select {
	case err := <-updated:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("configuration update deadlocked while refreshing remote plugin activation")
	}

	deadline := time.Now().Add(3 * time.Second)
	for pluginCommonConfigTestInstance.syncerRegistrations.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := pluginCommonConfigTestInstance.syncerRegistrations.Load(); got < 2 {
		t.Fatalf("activation dependents registered %d times, want local and remote activation registration", got)
	}
	if got := pluginCommonConfigTestInstance.configValue(); got != `{"value":"local"}` {
		t.Fatalf("configuration after remote activation = %s, want locally saved config", got)
	}
}

func TestUpdatePluginStatusDetectsActivationFromLocalSnapshot(t *testing.T) {
	registerPluginCommonConfigTestPlugin(t)
	previousStatus, err := plugin.StatusManager.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	plugin.StatusManager.SetRefreshFunc(nil)
	pluginCommonConfigTestInstance.skipWhileDisabled = true
	pluginCommonConfigTestInstance.syncerRegistrations.Store(0)
	pluginCommonConfigTestInstance.mu.Lock()
	pluginCommonConfigTestInstance.value = ""
	pluginCommonConfigTestInstance.mu.Unlock()
	if err := plugin.StatusManager.UnmarshalJSON([]byte(`{"plugin-common-config-refresh-test":false,"other":false}`)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		plugin.StatusManager.SetRefreshFunc(nil)
		if err := plugin.StatusManager.UnmarshalJSON(previousStatus); err != nil {
			t.Error(err)
		}
		pluginCommonConfigTestInstance.skipWhileDisabled = false
		pluginCommonConfigTestInstance.syncerRegistrations.Store(0)
	})

	repo := &pluginCommonTestConfigRepo{configs: map[string]string{
		pluginCommonConfigTestSlug: `{"value":"persisted"}`,
	}}
	service, data := newPluginCommonTestService(t, repo)
	t.Cleanup(func() {
		if err := data.DB.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx := context.Background()
	if err := service.configService.UpdateConfig(ctx, constant.PluginStatus,
		`{"plugin-common-config-refresh-test":true,"other":false}`); err != nil {
		t.Fatal(err)
	}
	if err := service.UpdatePluginStatus(ctx, "other", true); err != nil {
		t.Fatal(err)
	}
	if got := pluginCommonConfigTestInstance.configValue(); got != `{"value":"persisted"}` {
		t.Fatalf("remote activation was not applied after local status update: %s", got)
	}
	waitForPluginSyncerRegistrations(t, 1)
}

func TestPluginConfigUpdateSerializesWithCacheOperations(t *testing.T) {
	registerPluginCommonConfigTestPlugin(t)
	previousStatus, err := plugin.StatusManager.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := plugin.StatusManager.UnmarshalJSON([]byte(`{"plugin-common-config-refresh-test":true}`)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := plugin.StatusManager.UnmarshalJSON(previousStatus); err != nil {
			t.Error(err)
		}
	})

	service, data := newPluginCommonTestService(t, &pluginCommonTestConfigRepo{})
	data.Cache = &synchronizedPluginCache{
		delegate: pluginCommonConfigTestInstance,
		lock:     pluginconfig.LockFor(pluginCommonConfigTestSlug),
	}
	t.Cleanup(func() {
		if err := data.DB.Close(); err != nil {
			t.Error(err)
		}
	})

	ctx := context.Background()
	const iterations, writers = 100, 4
	pluginCommonConfigTestInstance.syncerRegistrations.Store(0)
	start := make(chan struct{})
	var operations sync.WaitGroup
	for range 4 {
		operations.Go(func() {
			<-start
			for range iterations {
				if _, _, err := data.Cache.GetString(ctx, "key"); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	for range writers {
		operations.Go(func() {
			<-start
			for range iterations {
				if err := service.UpdatePluginConfig(ctx, &schema.UpdatePluginConfigReq{
					PluginSlugName: pluginCommonConfigTestSlug,
					ConfigFields:   map[string]any{"value": "updated"},
				}); err != nil {
					t.Error(err)
					return
				}
			}
		})
	}
	close(start)
	operations.Wait()
	// Each save schedules an asynchronous registration on the shared test
	// plugin. Drain those callbacks before the next test resets its counter.
	waitForPluginSyncerRegistrations(t, writers*iterations)
}

func newActivationTestService(t *testing.T) (*PluginCommonService, *pluginCommonTestConfigRepo) {
	t.Helper()
	registerPluginCommonConfigTestPlugin(t)
	service, status := newPluginStatusSnapshotTestService(t)
	service.data = &basedata.Data{}
	repo := &pluginCommonTestConfigRepo{configs: map[string]string{
		pluginCommonConfigTestSlug: `{"value":"initial"}`,
		"other":                    `{}`,
	}}
	service.pluginConfigRepo = repo
	require.NoError(t, plugin.StatusManager.UnmarshalJSON([]byte(`{}`)))
	setStoredPluginStatus(t, status, `{"plugin-common-config-refresh-test":true,"other":false}`)
	instance := pluginCommonConfigTestInstance
	instance.skipWhileDisabled = true
	instance.configCalls.Store(0)
	instance.syncerRegistrations.Store(0)
	t.Cleanup(func() {
		instance.skipWhileDisabled = false
		instance.syncerRegistrations.Store(0)
	})
	// Match startup: lazy status checks are installed after initialization.
	plugin.StatusManager.SetRefreshFunc(nil)
	service.initPluginData()
	waitForPluginSyncerRegistrations(t, 1)
	plugin.StatusManager.SetRefreshFunc(func() { service.refreshPluginStatus(context.Background()) })
	return service, repo
}

func TestPluginStartupAppliesEnabledConfigOnce(t *testing.T) {
	newActivationTestService(t)
	require.Equal(t, int64(1), pluginCommonConfigTestInstance.configCalls.Load())
	require.Equal(t, int64(1), pluginCommonConfigTestInstance.syncerRegistrations.Load())
}

func TestPluginConfigSaveDuringOtherPluginActivation(t *testing.T) {
	service, _ := newActivationTestService(t)
	ctx := context.Background()
	require.NoError(t, service.configService.UpdateConfig(ctx, constant.PluginStatus,
		`{"plugin-common-config-refresh-test":true,"other":true}`))
	expirePluginStatusSnapshot(service)

	// ConfigReceiver checks IsEnabled while holding its own config lock.
	// Activating "other" must not try to acquire that lock a second time.
	done := make(chan error, 1)
	go func() {
		done <- service.UpdatePluginConfig(ctx, &schema.UpdatePluginConfigReq{
			PluginSlugName: pluginCommonConfigTestSlug,
			ConfigFields:   map[string]any{"value": "saved"},
		})
	}()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("config save blocked while activating another plugin")
	}
	require.True(t, plugin.StatusManager.IsEnabled("other"))
	require.JSONEq(t, `{"value":"saved"}`, pluginCommonConfigTestInstance.configValue())
	waitForPluginSyncerRegistrations(t, 2)
}

func TestPluginActivationPreservesPendingConfigRefresh(t *testing.T) {
	service, repo := newActivationTestService(t)
	ctx := context.Background()
	repo.set(pluginCommonConfigTestSlug, `{"value":"remote"}`)
	require.NoError(t, service.configService.UpdateConfig(ctx, constant.PluginStatus,
		`{"plugin-common-config-refresh-test":true,"other":true}`))
	expirePluginStatusSnapshot(service)
	require.True(t, plugin.StatusManager.IsEnabled("other"))
	// A configuration change must be consumed by the same refresh that
	// registers its syncer, otherwise the old index is cleared without a rebuild.
	require.JSONEq(t, `{"value":"initial"}`, pluginCommonConfigTestInstance.configValue())
	require.NoError(t, service.refreshPluginConfigs(ctx, false, true))
	waitForPluginSyncerRegistrations(t, 2)
	require.JSONEq(t, `{"value":"remote"}`, pluginCommonConfigTestInstance.configValue())
	require.NoError(t, service.refreshPluginConfigs(ctx, false, true))
	require.Equal(t, int64(2), pluginCommonConfigTestInstance.configCalls.Load())
	require.Equal(t, int64(2), pluginCommonConfigTestInstance.syncerRegistrations.Load())
}

func TestPluginStartupWaitsForAppliedConfig(t *testing.T) {
	registerPluginCommonConfigTestPlugin(t)
	for _, tc := range []struct {
		name    string
		config  string
		readErr error
	}{
		{name: "missing row"},
		{name: "unavailable repository", readErr: fmt.Errorf("read failed")},
		{name: "malformed JSON", config: "{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service, status := newPluginStatusSnapshotTestService(t)
			plugin.StatusManager.SetRefreshFunc(nil)
			setStoredPluginStatus(t, status, `{"plugin-common-config-refresh-test":true}`)
			cache := memory.NewCache()
			service.data = &basedata.Data{Cache: cache}
			repo := &pluginCommonTestConfigRepo{readError: tc.readErr}
			if tc.config != "" {
				repo.set(pluginCommonConfigTestSlug, tc.config)
			}
			service.pluginConfigRepo = repo
			instance := pluginCommonConfigTestInstance
			instance.syncerRegistrations.Store(0)
			instance.configCalls.Store(0)
			service.initPluginData()
			require.True(t, plugin.StatusManager.IsEnabled(pluginCommonConfigTestSlug))
			require.Same(t, cache, service.data.Cache)
			require.Zero(t, instance.configCalls.Load())
			require.False(t, service.configReady(instance))

			repo.readError = nil
			repo.set(pluginCommonConfigTestSlug, `{"value":"restored"}`)
			require.NoError(t, service.refreshPluginConfigs(t.Context(), false, true))
			waitForPluginSyncerRegistrations(t, 1)
			require.EqualValues(t, 1, instance.syncerRegistrations.Load())
			require.EqualValues(t, 1, instance.configCalls.Load())
			require.Same(t, cache, service.data.Cache, "only restart may change the cache backend")
		})
	}
}

type configurableSearchStub struct {
	plugin.Search
	config        string
	registrations atomic.Int64
}

func (*configurableSearchStub) Info() plugin.Info {
	return plugin.Info{SlugName: "plugin-common-search-test"}
}

func (*configurableSearchStub) ConfigFields() []plugin.ConfigField { return nil }

func (p *configurableSearchStub) SearchContents(context.Context, *plugin.SearchBasicCond) ([]plugin.SearchResult, int64, error) {
	return []plugin.SearchResult{{ID: p.config}}, 1, nil
}

func (p *configurableSearchStub) ConfigReceiver(value []byte) error {
	// Like some real plugins, replace the live client before validating it.
	p.config = string(value)
	if string(value) == "{}" {
		return fmt.Errorf("missing host")
	}
	return nil
}

func (p *configurableSearchStub) RegisterSyncer(context.Context, plugin.SearchSyncer) {
	p.registrations.Add(1)
}

var registerSearchStub = sync.OnceValue(func() *configurableSearchStub {
	p := &configurableSearchStub{}
	plugin.Register(p)
	return p
})

func TestSearchSyncerWaitsForFirstSuccessfulConfig(t *testing.T) {
	search := registerSearchStub()
	slug := search.Info().SlugName
	for _, source := range []string{"local save", "replica refresh"} {
		t.Run(source, func(t *testing.T) {
			service, _ := newPluginStatusSnapshotTestService(t)
			plugin.StatusManager.SetRefreshFunc(nil)
			plugin.StatusManager.Enable(slug, true)
			plugin.StatusManager.SetConfigReadyFunc(service.configReady)
			service.data = &basedata.Data{}
			repo := &pluginCommonTestConfigRepo{}
			service.pluginConfigRepo = repo
			require.True(t, service.configReady(struct{ plugin.Search }{search}), "plugins without Config require no row")
			available := func() bool {
				found := false
				_ = plugin.CallSearch(func(p plugin.Search) error {
					if p.Info().SlugName == slug {
						found = true
					}
					return nil
				})
				return found
			}
			synctest.Test(t, func(t *testing.T) {
				search.registrations.Store(0)
				service.applyPluginActivation(t.Context(), slug)
				require.False(t, available())
				repo.set(slug, "{}")
				require.NoError(t, service.refreshPluginConfigs(t.Context(), false, true))
				synctest.Wait()
				require.Zero(t, search.registrations.Load())
				require.False(t, available())
				require.True(t, plugin.StatusManager.IsEnabled(slug))
				if source == "local save" {
					require.NoError(t, service.UpdatePluginConfig(t.Context(), &schema.UpdatePluginConfigReq{
						PluginSlugName: slug, ConfigFields: map[string]any{"host": "localhost"},
					}))
				} else {
					repo.set(slug, `{"host":"localhost"}`)
				}
				require.NoError(t, service.refreshPluginConfigs(t.Context(), false, true))
				synctest.Wait()
				require.EqualValues(t, 1, search.registrations.Load())
				require.True(t, available())
			})
		})
	}
}

func TestSearchReloadsPreviousValueAfterFailure(t *testing.T) {
	search := registerSearchStub()
	slug := search.Info().SlugName
	const good = `{"host":"original"}`
	for _, failure := range []string{"remote receiver", "local receiver", "persistence"} {
		t.Run(failure, func(t *testing.T) {
			service, _ := newPluginStatusSnapshotTestService(t)
			plugin.StatusManager.SetRefreshFunc(nil)
			plugin.StatusManager.SetConfigReadyFunc(service.configReady)
			plugin.StatusManager.Enable(slug, true)
			repo := &pluginCommonTestConfigRepo{}
			service.pluginConfigRepo = repo
			repo.set(slug, good)
			ctx := t.Context()
			require.NoError(t, service.refreshPluginConfigs(ctx, true, false))
			var provider plugin.Search
			require.NoError(t, plugin.CallSearch(func(s plugin.Search) error {
				if s.Info().SlugName == slug {
					provider = s
				}
				return nil
			}))
			require.NotNil(t, provider)
			if failure == "remote receiver" {
				repo.set(slug, "{}")
				require.NoError(t, service.refreshPluginConfigs(ctx, false, false))
				repo.set(slug, good)
			} else {
				fields := map[string]any{}
				if failure == "persistence" {
					repo.saveError = fmt.Errorf("save failed")
					fields["host"] = "unsaved"
				}
				require.Error(t, service.UpdatePluginConfig(ctx, &schema.UpdatePluginConfigReq{PluginSlugName: slug, ConfigFields: fields}))
			}
			require.False(t, service.configReady(search))
			_, _, err := provider.SearchContents(ctx, nil)
			require.Error(t, err)
			require.NoError(t, service.refreshPluginConfigs(ctx, false, false))
			results, _, err := provider.SearchContents(ctx, nil)
			require.NoError(t, err)
			require.JSONEq(t, good, results[0].ID)
		})
	}
}

func TestConfigTickActivatesAndRegistersSearchOnce(t *testing.T) {
	registerPluginCommonConfigTestPlugin(t)
	service, status := newPluginStatusSnapshotTestService(t)
	service.data = &basedata.Data{}
	repo := &pluginCommonTestConfigRepo{}
	service.pluginConfigRepo = repo
	plugin.StatusManager.SetConfigReadyFunc(service.configReady)
	require.NoError(t, plugin.StatusManager.UnmarshalJSON([]byte("{}")))
	setStoredPluginStatus(t, status, `{"plugin-common-config-refresh-test":true}`)
	repo.set(pluginCommonConfigTestSlug, `{"value":"remote"}`)
	instance := pluginCommonConfigTestInstance
	instance.configCalls.Store(0)
	instance.syncerRegistrations.Store(0)
	require.NoError(t, service.refreshPluginConfigs(t.Context(), false, true))
	waitForPluginSyncerRegistrations(t, 1)
	require.NoError(t, service.refreshPluginConfigs(t.Context(), false, true))
	require.EqualValues(t, 1, instance.configCalls.Load())
	require.EqualValues(t, 1, instance.syncerRegistrations.Load())
}

func TestRetainedSearchProvidersSerializeWithReload(t *testing.T) {
	registerPluginCommonConfigTestPlugin(t)
	slug := registerSearchStub().Info().SlugName
	service, _ := newPluginStatusSnapshotTestService(t)
	plugin.StatusManager.SetRefreshFunc(nil)
	plugin.StatusManager.SetConfigReadyFunc(service.configReady)
	plugin.StatusManager.Enable(slug, true)
	plugin.StatusManager.Enable(pluginCommonConfigTestSlug, true)
	repo := &pluginCommonTestConfigRepo{}
	service.pluginConfigRepo = repo
	reload := func(i int) error {
		value := fmt.Sprintf(`{"id":%d}`, i)
		repo.set(slug, value)
		repo.set(pluginCommonConfigTestSlug, value)
		return service.refreshPluginConfigs(t.Context(), false, false)
	}
	require.NoError(t, reload(0))
	var search plugin.Search
	var vector plugin.VectorSearch
	require.NoError(t, plugin.CallSearch(func(p plugin.Search) error {
		if p.Info().SlugName == slug {
			search = p
		}
		return nil
	}))
	require.NoError(t, plugin.CallVectorSearch(func(p plugin.VectorSearch) error {
		if p.Info().SlugName == pluginCommonConfigTestSlug {
			vector = p
		}
		return nil
	}))
	require.NotNil(t, search)
	require.NotNil(t, vector)

	// Exercise providers retained after discovery, with intentionally unlocked
	// plugin fields so -race catches a missing read lock in either adapter.
	var wg sync.WaitGroup
	wg.Go(func() {
		for i := 1; i <= 100; i++ {
			if err := reload(i); err != nil {
				t.Error(err)
				return
			}
		}
	})
	for range 100 {
		_, _, err := search.SearchContents(t.Context(), nil)
		require.NoError(t, err)
		_, err = vector.SearchSimilar(t.Context(), "query", 1)
		require.NoError(t, err)
	}
	wg.Wait()
}
