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
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/service/mock"
	"github.com/apache/answer/internal/service/siteinfo_common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

func TestSetVisitCookiesSecureOnlyOverHTTPS(t *testing.T) {
	gin.SetMode(gin.TestMode)
	tests := []struct {
		name           string
		siteURL        string
		forwardedProto string
		wantDomain     string
		wantSecure     bool
	}{
		{name: "http domain", siteURL: "http://answer.example", wantDomain: "answer.example"},
		{name: "http IP with port", siteURL: "http://192.0.2.10:9080", wantDomain: "192.0.2.10"},
		{name: "http behind http proxy", siteURL: "http://answer.example", forwardedProto: "http", wantDomain: "answer.example"},
		{name: "http behind https proxy", siteURL: "http://answer.example", forwardedProto: "https", wantDomain: "answer.example", wantSecure: true},
		{name: "https domain", siteURL: "https://answer.example", wantDomain: "answer.example", wantSecure: true},
		{name: "https with port and path", siteURL: "https://answer.example:8443/qa", wantDomain: "answer.example", wantSecure: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			siteInfoRepo := mock.NewMockSiteInfoRepo(gomock.NewController(t))
			siteInfoRepo.EXPECT().GetByType(gomock.Any(), constant.SiteTypeGeneral, gomock.Any()).
				Return(&entity.SiteInfo{Content: `{"site_url":"` + tt.siteURL + `"}`}, true, nil)
			uc := &UserController{siteInfoCommonService: siteinfo_common.NewSiteInfoCommonService(siteInfoRepo)}

			recorder := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(recorder)
			ctx.Request = httptest.NewRequest(http.MethodGet, "/answer/api/v1/user/info", nil)
			if tt.forwardedProto != "" {
				ctx.Request.Header.Set("X-Forwarded-Proto", tt.forwardedProto)
			}
			uc.setVisitCookies(ctx, "visit-token", false)

			cookies := recorder.Result().Cookies()
			require.Len(t, cookies, 1)
			require.Equal(t, constant.UserVisitCookiesCacheKey, cookies[0].Name)
			require.Equal(t, "visit-token", cookies[0].Value)
			require.Equal(t, tt.wantDomain, cookies[0].Domain)
			require.Equal(t, tt.wantSecure, cookies[0].Secure)
			require.True(t, cookies[0].HttpOnly)
		})
	}
}
