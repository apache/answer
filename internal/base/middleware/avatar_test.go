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
	"context"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/base/data"
	"github.com/apache/answer/internal/entity"
	authrepo "github.com/apache/answer/internal/repo/auth"
	authservice "github.com/apache/answer/internal/service/auth"
	"github.com/apache/answer/internal/service/service_config"
	"github.com/apache/answer/internal/service/siteinfo_common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestContentTypeByExt(t *testing.T) {
	// compare the media type only: mime.TypeByExtension may add parameters (e.g. charset)
	// depending on the platform's MIME database
	assert.Equal(t, "image/svg+xml", mediaType(t, contentTypeByExt(".svg")))
	assert.Equal(t, "image/png", mediaType(t, contentTypeByExt(".png")))
	assert.Equal(t, "image/jpeg", mediaType(t, contentTypeByExt(".JPG")))
	assert.Equal(t, "image/webp", mediaType(t, contentTypeByExt(".webp")))
	assert.Equal(t, "application/octet-stream", contentTypeByExt(""))
	assert.Equal(t, "application/octet-stream", contentTypeByExt("."))
	// unknown extension keeps the legacy behaviour
	assert.Equal(t, "image/unknownext", contentTypeByExt(".unknownext"))
}

func TestAvatarThumbSetsContentTypeForUploads(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use((&AvatarMiddleware{}).AvatarThumb())
	r.GET("/uploads/branding/:file", func(ctx *gin.Context) { ctx.Status(http.StatusOK) })

	for path, want := range map[string]string{
		"/uploads/branding/logo.svg": "image/svg+xml",
		"/uploads/branding/logo.png": "image/png",
	} {
		w := httptest.NewRecorder()
		req, _ := http.NewRequest(http.MethodGet, path, nil)
		req.RequestURI = path // set by the real server; the middleware reads it
		r.ServeHTTP(w, req)
		assert.Equal(t, want, mediaType(t, w.Header().Get("Content-Type")), path)
	}
}

func TestAvatarThumbDoesNotBypassVisitAuthViaBrandingRoute(t *testing.T) {
	ctx := context.Background()
	cache, cleanup, err := data.NewCache(&data.CacheConf{})
	require.NoError(t, err)
	t.Cleanup(cleanup)

	authSvc := authservice.NewAuthService(authrepo.NewAuthRepo(&data.Data{Cache: cache}), nil)
	_, visitToken, err := authSvc.SetUserCacheInfo(ctx, &entity.UserCacheInfo{
		UserID:      "avatar-auth-user",
		UserStatus:  entity.UserStatusAvailable,
		EmailStatus: entity.EmailStatusAvailable,
	})
	require.NoError(t, err)

	uploadDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(uploadDir, constant.AvatarSubPath), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(uploadDir, constant.BrandingSubPath), 0o755))
	secretBytes := []byte("private-avatar-bytes")
	require.NoError(t, os.WriteFile(filepath.Join(uploadDir, constant.AvatarSubPath, "secret.png"), secretBytes, 0o600))

	gin.SetMode(gin.TestMode)
	r := gin.New()
	siteInfo := siteinfo_common.NewSiteInfoCommonService(visitAuthTestSiteInfoRepo{})
	authMW := NewAuthUserMiddleware(authSvc, siteInfo, nil)
	avatarMW := NewAvatarMiddleware(&service_config.ServiceConfig{UploadPath: uploadDir}, nil)
	static := r.Group("")
	static.Use(authMW.VisitAuth(), avatarMW.AvatarThumb())
	static.Static("/uploads/"+constant.AvatarSubPath, filepath.Join(uploadDir, constant.AvatarSubPath))
	static.Static("/uploads/"+constant.BrandingSubPath, filepath.Join(uploadDir, constant.BrandingSubPath))

	serve := func(rawTarget string, token string) *httptest.ResponseRecorder {
		req, reqErr := http.NewRequest(http.MethodGet, rawTarget, nil)
		require.NoError(t, reqErr)
		req.RequestURI = rawTarget
		if token != "" {
			req.AddCookie(&http.Cookie{Name: constant.UserVisitCookiesCacheKey, Value: token})
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w
	}

	// Unauthenticated requests to /uploads/branding/* containing "/uploads/avatar/"
	// in query or nested path must NOT serve private avatar files.
	for _, bypassTarget := range []string{
		"/uploads/branding/secret.png?/uploads/avatar/",
		"/uploads/branding/x/uploads/avatar/secret.png",
		"/uploads/branding/../avatar/secret.png",
	} {
		w := serve(bypassTarget, "")
		assert.Equal(t, http.StatusNotFound, w.Code, bypassTarget)
		assert.NotContains(t, w.Body.String(), string(secretBytes), bypassTarget)
	}

	// Unauthenticated direct avatar request is blocked by VisitAuth.
	w := serve("/uploads/avatar/secret.png", "")
	assert.Equal(t, http.StatusFound, w.Code)
	assert.Equal(t, "/403", w.Header().Get("Location"))

	// Authenticated direct avatar request succeeds; missing avatar returns 404.
	w = serve("/uploads/avatar/secret.png", visitToken)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, secretBytes, w.Body.Bytes())

	w = serve("/uploads/avatar/missing.png", visitToken)
	assert.Equal(t, http.StatusNotFound, w.Code)
}

// mediaType strips any parameters from a Content-Type value
func mediaType(t *testing.T, contentType string) string {
	t.Helper()
	mt, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatalf("invalid content type %q: %v", contentType, err)
	}
	return mt
}
