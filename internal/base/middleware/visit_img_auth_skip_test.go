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
	"github.com/stretchr/testify/assert"
)

func TestVisitAuthSkipNeedsTrueValue(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for value, skipped := range map[string]bool{"true": true, "1": true, "false": false, "0": false} {
		t.Run(value, func(t *testing.T) {
			t.Setenv("SKIP_FILE_ACCESS_VERIFY", value)
			reached := false
			r := gin.New()
			// a nil service panics if the check is not skipped
			am := &AuthUserMiddleware{}
			r.Use(gin.CustomRecovery(func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusInternalServerError) }))
			r.GET("/uploads/post/a.txt", am.VisitAuth(), func(c *gin.Context) { reached = true })
			r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/uploads/post/a.txt", nil))
			assert.Equal(t, skipped, reached)
		})
	}
}
