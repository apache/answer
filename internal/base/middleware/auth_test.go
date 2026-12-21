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
	"time"

	"github.com/apache/answer/internal/base/data"
	"github.com/apache/answer/internal/entity"
	authrepo "github.com/apache/answer/internal/repo/auth"
	"github.com/apache/answer/internal/service/auth"
	pat "github.com/apache/answer/internal/service/personal_access_token"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestExtractTokenDoesNotReadQueryParameters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	ctx.Request = httptest.NewRequest("GET", "/?Authorization=Bearer%20query-token", nil)
	if token := ExtractToken(ctx); token != "" {
		t.Fatalf("query token was accepted: %q", token)
	}

	ctx.Request.Header.Set("Authorization", "Bearer header-token")
	if token := ExtractToken(ctx); token != "header-token" {
		t.Fatalf("header token = %q, want header-token", token)
	}
}

func TestPrivateReadsCheckCurrentAccountStatus(t *testing.T) {
	gin.SetMode(gin.TestMode)
	cache, cleanup, err := data.NewCache(&data.CacheConf{})
	require.NoError(t, err)
	t.Cleanup(cleanup)
	sessions := auth.NewAuthService(authrepo.NewAuthRepo(&data.Data{Cache: cache}), nil)
	owner := &entity.UserCacheInfo{
		UserID: "42", UserStatus: entity.UserStatusAvailable, EmailStatus: entity.EmailStatusAvailable,
	}
	session, _, err := sessions.SetUserCacheInfo(t.Context(), owner)
	require.NoError(t, err)
	tokens := pat.NewService(&middlewarePATRepository{})
	created, err := tokens.Create(t.Context(), pat.CreateInput{
		UserID: owner.UserID, Name: "reader", Scopes: []string{pat.ScopeQuestionRead}, ExpiresAt: time.Now().Add(time.Hour),
	})
	require.NoError(t, err)

	security := &middlewarePATSecurityLoader{enabled: true, loginRequired: true}
	authorizer := newPATRequestAuthorizer(tokens, middlewarePATUserLoader{owner}, security)
	middleware := NewAuthUserMiddleware(sessions, security, authorizer)
	const path = "/answer/api/v1/question/info"
	router := gin.New()
	router.GET(path, middleware.Auth(), middleware.EjectUserBySiteInfo(), func(ctx *gin.Context) {
		ctx.Status(http.StatusNoContent)
	})

	for _, tc := range []struct {
		name        string
		userStatus  int
		emailStatus int
		want        int
	}{
		{"available", entity.UserStatusAvailable, entity.EmailStatusAvailable, http.StatusNoContent},
		{"suspended", entity.UserStatusSuspended, entity.EmailStatusAvailable, http.StatusForbidden},
		{"deleted", entity.UserStatusDeleted, entity.EmailStatusAvailable, http.StatusUnauthorized},
		{"inactive", entity.UserStatusAvailable, entity.EmailStatusToBeVerified, http.StatusForbidden},
		{"unknown status", 0, entity.EmailStatusAvailable, http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner.UserStatus, owner.EmailStatus = tc.userStatus, tc.emailStatus
			require.NoError(t, sessions.SetUserStatus(t.Context(), owner))
			t.Run("PAT", func(t *testing.T) {
				response := performReadRequest(router, path, "Bearer "+created.Token)
				require.Equal(t, tc.want, response.Code)
			})
			t.Run("session", func(t *testing.T) {
				response := performReadRequest(router, path, "Bearer "+session)
				require.Equal(t, tc.want, response.Code)
			})
		})
	}

	t.Run("anonymous", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, performReadRequest(router, path, "").Code)
		security.loginRequired = false
		require.Equal(t, http.StatusNoContent, performReadRequest(router, path, "").Code)
	})
}
