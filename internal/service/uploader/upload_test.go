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

package uploader

import (
	"context"
	"net/http/httptest"
	"testing"

	"github.com/apache/answer/internal/base/pluginconfig"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/internal/service/siteinfo_common"
	"github.com/apache/answer/plugin"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type uploadSiteInfo struct {
	siteinfo_common.SiteInfoCommonService
}

func (uploadSiteInfo) GetSiteAdvanced(context.Context) (*schema.SiteAdvancedResp, error) {
	return &schema.SiteAdvancedResp{}, nil
}

type testStorage struct {
	t *testing.T
}

func (*testStorage) Info() plugin.Info {
	return plugin.Info{SlugName: "test-storage"}
}

func (s *testStorage) UploadFile(_ *plugin.GinContext, _ plugin.UploadFileCondition) plugin.UploadFileResponse {
	lock := pluginconfig.LockFor(s.Info().SlugName)
	if lock.TryLock() {
		lock.Unlock()
		s.t.Error("storage configuration can change before the upload URL is built")
	}
	return plugin.UploadFileResponse{FullURL: "https://storage.example/file.png"}
}

func TestUploadExcludesStorageConfigUpdates(t *testing.T) {
	storage := &testStorage{t: t}
	original := plugin.CallStorage
	t.Cleanup(func() { plugin.CallStorage = original })
	plugin.CallStorage = func(fn plugin.Caller[plugin.Storage]) error { return fn(storage) }

	service := uploaderService{siteInfoService: uploadSiteInfo{}}
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	url, err := service.tryToUploadByPlugin(ctx, plugin.UserPost)
	require.NoError(t, err)
	require.Equal(t, "https://storage.example/file.png", url)

	lock := pluginconfig.LockFor(storage.Info().SlugName)
	require.True(t, lock.TryLock(), "configuration must be writable after upload")
	lock.Unlock()
}
