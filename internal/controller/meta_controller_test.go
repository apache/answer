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
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/base/handler"
	"github.com/apache/answer/internal/schema"
	"github.com/gin-gonic/gin"
	"github.com/segmentfault/pacman/i18n"
	"github.com/stretchr/testify/require"
)

type reactionContextFixture struct {
	ctx context.Context
}

func (f *reactionContextFixture) AddOrUpdateReaction(ctx context.Context, _ *schema.UpdateReactionReq) (*schema.GetReactionByObjectIdResp, error) {
	f.ctx = ctx
	return &schema.GetReactionByObjectIdResp{}, nil
}

func (f *reactionContextFixture) GetReactionByObjectId(ctx context.Context, _ *schema.GetReactionReq) (*schema.GetReactionByObjectIdResp, error) {
	f.ctx = ctx
	return &schema.GetReactionByObjectIdResp{}, nil
}

func TestReactionContextSurvivesGinReuse(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		t.Run(method, func(t *testing.T) {
			service := &reactionContextFixture{}
			controller := &MetaController{metaService: service}
			response := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(response)
			ctx.Set(constant.AcceptLanguageFlag, i18n.Language("zh_CN"))
			ctx.Set(constant.ShortIDFlag, true)
			requestCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			ctx.Request = httptest.NewRequestWithContext(requestCtx, method, "/meta/reaction?object_id=10010000000000001", strings.NewReader(`{"object_id":"10010000000000001","emoji":"heart","reaction":"activate"}`))
			ctx.Request.Header.Set("Content-Type", "application/json")
			if method == http.MethodGet {
				controller.GetReaction(ctx)
			} else {
				controller.AddOrUpdateReaction(ctx)
			}
			require.Equal(t, http.StatusOK, response.Code)
			require.NotNil(t, service.ctx)
			// database/sql may inspect a query context after its handler returns.
			// Reusing the Gin context must not change that query's cancellation.
			ctx.Request = httptest.NewRequest(http.MethodGet, "/next-request", nil)
			ctx.Set(constant.AcceptLanguageFlag, i18n.Language("en_US"))
			ctx.Set(constant.ShortIDFlag, false)
			cancel()
			require.ErrorIs(t, service.ctx.Err(), context.Canceled)
			require.Equal(t, requestCtx.Done(), service.ctx.Done())
			require.Equal(t, i18n.Language("zh_CN"), handler.GetLangByCtx(service.ctx))
			require.True(t, handler.GetEnableShortID(service.ctx))
		})
	}
}
