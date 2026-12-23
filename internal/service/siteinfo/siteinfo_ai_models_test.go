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

package siteinfo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/apache/answer/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSiteInfoService_GetAIModels_InvalidResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>oops</html>"))
	}))
	defer server.Close()

	resp, err := (&SiteInfoService{}).GetAIModels(context.Background(),
		&schema.GetAIModelsReq{APIHost: server.URL, APIKey: "test-key"})

	require.Error(t, err)
	assert.Empty(t, resp)
}

func TestSiteInfoService_GetAIModels_Timeout(t *testing.T) {
	defer func(timeout time.Duration) { aiModelsRequestTimeout = timeout }(aiModelsRequestTimeout)
	aiModelsRequestTimeout = 100 * time.Millisecond

	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) {
		<-release
	}))
	defer server.Close()
	defer close(release)

	result := make(chan error, 1)
	go func() {
		_, err := (&SiteInfoService{}).GetAIModels(context.Background(),
			&schema.GetAIModelsReq{APIHost: server.URL, APIKey: "test-key"})
		result <- err
	}()

	select {
	case err := <-result:
		require.Error(t, err)
	case <-time.After(5 * time.Second):
		t.Fatal("GetAIModels did not time out")
	}
}
