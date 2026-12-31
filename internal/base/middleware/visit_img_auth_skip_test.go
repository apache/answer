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

package middleware

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/apache/answer/internal/service/siteinfo_common"
	"github.com/gin-gonic/gin"
)

// TestVisitAuthSkipNeedsTrueValue checks the access result of a private upload.
// The site requires login and the request carries no visit token, so the file is
// served only when SKIP_FILE_ACCESS_VERIFY is true.
func TestVisitAuthSkipNeedsTrueValue(t *testing.T) {
	filePath := filepath.Join(t.TempDir(), "private.txt")
	if err := os.WriteFile(filePath, []byte("private upload"), 0o600); err != nil {
		t.Fatalf("create private upload: %v", err)
	}

	serve := func() *httptest.ResponseRecorder {
		gin.SetMode(gin.TestMode)
		engine := gin.New()
		siteInfo := siteinfo_common.NewSiteInfoCommonService(visitAuthTestSiteInfoRepo{})
		authMiddleware := NewAuthUserMiddleware(nil, siteInfo, nil)
		engine.Use(authMiddleware.VisitAuth())
		engine.StaticFile("/uploads/post/private.txt", filePath)
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/uploads/post/private.txt", nil))
		return recorder
	}

	for value, skipped := range map[string]bool{
		"true":  true,
		"1":     true,
		"false": false,
		"0":     false,
		"yes":   false,
		"":      false,
	} {
		t.Run("value="+value, func(t *testing.T) {
			t.Setenv("SKIP_FILE_ACCESS_VERIFY", value)
			response := serve()
			if skipped {
				if response.Code != http.StatusOK {
					t.Fatalf("SKIP_FILE_ACCESS_VERIFY=%q returned status=%d, want %d", value, response.Code, http.StatusOK)
				}
				return
			}
			if response.Code != http.StatusFound || response.Header().Get("Location") != "/403" {
				t.Fatalf("SKIP_FILE_ACCESS_VERIFY=%q returned status=%d location=%q, want 302 /403",
					value, response.Code, response.Header().Get("Location"))
			}
		})
	}
}
