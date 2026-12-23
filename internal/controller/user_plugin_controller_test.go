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

package controller

import (
	"net/http/httptest"
	"testing"

	"github.com/apache/answer/internal/base/pluginconfig"
	"github.com/apache/answer/plugin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type userConfigReader struct {
	plugin.UserConfig
	t *testing.T
}

func (*userConfigReader) Info() plugin.Info {
	return plugin.Info{SlugName: "user-config-reader"}
}

func (p *userConfigReader) UserConfigFields() []plugin.ConfigField {
	lock := pluginconfig.LockFor(p.Info().SlugName)
	if lock.TryLock() {
		lock.Unlock()
		p.t.Error("plugin configuration can change while reading user fields")
	}
	return []plugin.ConfigField{{Name: "tip"}}
}

func TestUserPluginConfigFieldsExcludeUpdates(t *testing.T) {
	stub := &userConfigReader{t: t}
	original := plugin.CallUserConfig
	t.Cleanup(func() { plugin.CallUserConfig = original })
	plugin.CallUserConfig = func(fn plugin.Caller[plugin.UserConfig]) error { return fn(stub) }

	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	resp := userPluginConfigFields(ctx, stub.Info().SlugName)
	require.Len(t, resp.ConfigFields, 1)
	require.Equal(t, "tip", resp.ConfigFields[0].Name)
}
