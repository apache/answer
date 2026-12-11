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
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/base/handler"
	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	pat "github.com/apache/answer/internal/service/personal_access_token"
	"github.com/gin-gonic/gin"
	"github.com/segmentfault/pacman/errors"
)

type mcpRequestKey struct{}

// MCPRequest contains immutable values copied at the HTTP ingress. No pooled
// Gin context is retained by asynchronous MCP calls.
type MCPRequest struct {
	Credential string
	ClientIP   string
	UserAgent  string
	Language   string
}

func MCPRequestFromContext(ctx context.Context) (MCPRequest, bool) {
	value, ok := ctx.Value(mcpRequestKey{}).(MCPRequest)
	return value, ok
}

func MCPIdentityBinding(ctx context.Context) string {
	request, ok := MCPRequestFromContext(ctx)
	if !ok {
		return ""
	}
	digest := sha256.Sum256([]byte(request.Credential))
	return hex.EncodeToString(digest[:])
}

type MCPAccess struct {
	User   *entity.UserCacheInfo
	Token  *pat.AuthenticatedToken
	Config *schema.SiteMCPResp
}

func (a *MCPAccess) AuthorizeTool(name string) error {
	write, known := constant.MCPToolKind(name)
	if !known || a.Config == nil || !a.Config.Enabled {
		return errors.Forbidden(reason.ErrFeatureDisabled).WithMsg("This MCP tool is disabled")
	}
	if write && !a.Config.Writable {
		return errors.Forbidden(reason.ErrFeatureDisabled).WithMsg("MCP writes are disabled for this site")
	}
	if a.Token == nil {
		if write {
			return errors.Forbidden(reason.ForbiddenError).WithMsg("MCP writes require a user-owned personal access token")
		}
		return nil
	}
	allowed, required := pat.AuthorizeTool(name, a.Token.Scopes)
	if !allowed {
		return errors.Forbidden(reason.PersonalAccessTokenInsufficientScope).WithMsg("Required PAT scopes: " + strings.Join(required, ", "))
	}
	return nil
}

// ResolveMCP rechecks token/key validity and current instance/account policy for
// each invocation, rather than trusting identity cached when SSE connected.
func (am *AuthUserMiddleware) ResolveMCP(ctx context.Context) (*MCPAccess, error) {
	request, ok := MCPRequestFromContext(ctx)
	if !ok || request.Credential == "" {
		return nil, errors.Unauthorized(reason.UnauthorizedError)
	}
	access := &MCPAccess{}
	if strings.HasPrefix(request.Credential, pat.TokenPrefix) {
		token, user, err := am.patAuthorizer.Authenticate(ctx, request.Credential)
		if err != nil {
			return nil, err
		}
		if user.UserStatus == entity.UserStatusSuspended {
			return nil, errors.Forbidden(reason.UserSuspended)
		}
		if user.EmailStatus != entity.EmailStatusAvailable {
			return nil, errors.Forbidden(reason.EmailNeedToBeVerified)
		}
		access.Token, access.User = token, user
	} else {
		// JSON-RPC reads also use POST. Key scope is classified per tool.
		pass, err := am.authService.AuthAPIKey(ctx, true, request.Credential)
		if err != nil || !pass {
			return nil, errors.Unauthorized(reason.UnauthorizedError)
		}
	}
	config, err := am.siteInfoCommonService.GetSiteMCP(ctx)
	if err != nil {
		return nil, err
	}
	if config == nil || !config.Enabled {
		return nil, errors.Forbidden(reason.ErrFeatureDisabled)
	}
	access.Config = config
	return access, nil
}

func (am *AuthUserMiddleware) AuthMCP() gin.HandlerFunc {
	return func(ctx *gin.Context) {
		raw, candidate, valid := extractPAT(ctx)
		if candidate && !valid {
			handler.HandleResponse(ctx, errors.Unauthorized(reason.UnauthorizedError), nil)
			ctx.Abort()
			return
		}
		if !candidate {
			raw = ExtractToken(ctx)
		}
		metadata := MCPRequest{Credential: raw, ClientIP: ctx.ClientIP(), UserAgent: ctx.GetHeader("User-Agent"), Language: ctx.GetHeader("Accept-Language")}
		requestContext := context.WithValue(ctx.Request.Context(), mcpRequestKey{}, metadata)
		if _, err := am.ResolveMCP(requestContext); err != nil {
			handler.HandleResponse(ctx, err, nil)
			ctx.Abort()
			return
		}
		ctx.Request = ctx.Request.WithContext(requestContext)
		ctx.Next()
	}
}
