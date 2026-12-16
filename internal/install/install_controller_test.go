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

package install

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"

	"github.com/apache/answer/internal/base/path"
	"github.com/apache/answer/internal/base/translator"
	"github.com/gin-gonic/gin"
	"github.com/segmentfault/pacman/i18n"
	"github.com/stretchr/testify/require"
)

type initializedTranslator struct{}

func (initializedTranslator) Tr(_ i18n.Language, key string) string { return key }
func (initializedTranslator) TrWithData(_ i18n.Language, key string, _ any) string {
	return key
}
func (initializedTranslator) Dump(lang i18n.Language) ([]byte, error) {
	return json.Marshal(map[string]any{"ui": map[string]string{"language": string(lang)}})
}

func TestConcurrentLanguageRequestsReuseInitializedTranslator(t *testing.T) {
	// Run initializes the shared translator before accepting HTTP requests.
	// Language reads must not reload files or mutate its shared message maps.
	oldTranslator, oldPath := translator.GlobalTrans, path.I18nPath
	translator.GlobalTrans = initializedTranslator{}
	path.I18nPath = filepath.Join(t.TempDir(), "not-needed-after-startup")
	t.Cleanup(func() {
		translator.GlobalTrans = oldTranslator
		path.I18nPath = oldPath
	})

	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/language/config", GetLangMapping)
	type result struct {
		status int
		body   string
	}
	results := make(chan result, 8)
	var group sync.WaitGroup
	for range 8 {
		group.Go(func() {
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/language/config?lang=en_US", nil))
			results <- result{status: recorder.Code, body: recorder.Body.String()}
		})
	}
	group.Wait()
	close(results)
	for response := range results {
		require.Equal(t, http.StatusOK, response.status, response.body)
		require.JSONEq(t, `{"code":200,"reason":"base.success","msg":"base.success","data":{"ui":{"language":"en_US"}}}`, response.body)
	}
}
