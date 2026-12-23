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

package controller_admin

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/apache/answer/internal/base/pluginconfig"
	"github.com/apache/answer/plugin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type configReaderStub struct {
	plugin.Config
	t     *testing.T
	calls int
}

func (*configReaderStub) Info() plugin.Info {
	return plugin.Info{SlugName: "admin-config-reader"}
}

func (p *configReaderStub) ConfigFields() []plugin.ConfigField {
	p.calls++
	// A concurrent ConfigReceiver must not be able to enter while fields are read.
	lock := pluginconfig.LockFor(p.Info().SlugName)
	if lock.TryLock() {
		lock.Unlock()
		p.t.Error("ConfigFields was called without holding the plugin's read lock")
	}
	return []plugin.ConfigField{{Name: "key", Value: "test"}}
}

func TestAdminPluginConfigReadsExcludeUpdates(t *testing.T) {
	stub := &configReaderStub{t: t}
	original := plugin.CallConfig
	t.Cleanup(func() { plugin.CallConfig = original })
	plugin.CallConfig = func(fn plugin.Caller[plugin.Config]) error { return fn(stub) }

	controller := &PluginController{}
	for _, handle := range []gin.HandlerFunc{controller.GetPluginList, controller.GetPluginConfig} {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, "/?plugin_slug_name="+stub.Info().SlugName, nil)
		handle(ctx)
		require.Equal(t, http.StatusOK, recorder.Code)
	}
	require.Equal(t, 2, stub.calls)
}
