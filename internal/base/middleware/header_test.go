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
	"testing"

	"github.com/gin-gonic/gin"
)

func TestHeadersByRequestURI(t *testing.T) {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(HeadersByRequestURI())
	router.Any("/*path", func(ctx *gin.Context) { ctx.Status(http.StatusNoContent) })

	tests := []struct {
		name        string
		path        string
		wantNoIndex bool
	}{
		{name: "public API", path: "/answer/api/v1/question", wantNoIndex: true},
		{name: "API with base prefix", path: "/prefix/answer/api/v1/question", wantNoIndex: true},
		{name: "admin API", path: "/answer/admin/api/siteinfo", wantNoIndex: true},
		{name: "regular page", path: "/question/1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, tt.path, nil))
			if got := response.Header().Get("X-Robots-Tag"); tt.wantNoIndex && got != "noindex" {
				t.Fatalf("X-Robots-Tag = %q, want noindex", got)
			} else if !tt.wantNoIndex && got != "" {
				t.Fatalf("X-Robots-Tag = %q, want no header", got)
			}
		})
	}

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/question/1", nil))

	if got := response.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := response.Header().Get("Content-Security-Policy"); got != contentSecurityPolicy {
		t.Fatalf("Content-Security-Policy = %q, want %q", got, contentSecurityPolicy)
	}
}
