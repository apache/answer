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
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"sync"

	"github.com/apache/answer/internal/base/middleware"
	"github.com/apache/answer/internal/schema/mcp_tools"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	apierrors "github.com/segmentfault/pacman/errors"
)

// MCPGateway adapts tool calls to the existing guarded content operations.
// Session state contains credential fingerprints, never raw credentials or Gin contexts.
type MCPGateway struct {
	controller  *MCPController
	auth        *middleware.AuthUserMiddleware
	actions     mcpRESTDispatcher
	sessions    sync.Map
	definitions map[string]mcp.Tool
}

func NewMCPGateway(controller *MCPController, auth *middleware.AuthUserMiddleware, handler http.Handler, apiPrefix string) *MCPGateway {
	result := &MCPGateway{controller: controller, auth: auth, actions: mcpRESTDispatcher{handler: handler, prefix: apiPrefix}, definitions: make(map[string]mcp.Tool)}
	for _, tool := range mcp_tools.ParticipationTools() {
		result.definitions[tool.Name] = tool
	}
	return result
}

func (g *MCPGateway) Hooks() *server.Hooks {
	hooks := &server.Hooks{}
	hooks.AddOnRegisterSession(func(ctx context.Context, session server.ClientSession) {
		if binding := middleware.MCPIdentityBinding(ctx); binding != "" {
			g.sessions.Store(session.SessionID(), binding)
		}
	})
	hooks.AddOnUnregisterSession(func(_ context.Context, session server.ClientSession) { g.sessions.Delete(session.SessionID()) })
	return hooks
}

func (g *MCPGateway) MessageHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		expected, exists := g.sessions.Load(r.URL.Query().Get("sessionId"))
		if !exists || expected != middleware.MCPIdentityBinding(r.Context()) {
			http.Error(w, "MCP session credentials do not match", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (g *MCPGateway) FilterTools(ctx context.Context, tools []mcp.Tool) []mcp.Tool {
	access, err := g.auth.ResolveMCP(ctx)
	if err != nil {
		return nil
	}
	result := make([]mcp.Tool, 0, len(tools))
	for _, tool := range tools {
		if access.AuthorizeTool(tool.Name) == nil {
			result = append(result, tool)
		}
	}
	return result
}

func (g *MCPGateway) GuardTools(next server.ToolHandlerFunc) server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		session := server.ClientSessionFromContext(ctx)
		if session == nil {
			return mcpFailure(http.StatusUnauthorized, "base.unauthorized_error", "Missing MCP session", nil), nil
		}
		expected, exists := g.sessions.Load(session.SessionID())
		if !exists || expected != middleware.MCPIdentityBinding(ctx) {
			return mcpFailure(http.StatusForbidden, "base.forbidden_error", "MCP session credentials do not match", nil), nil
		}
		access, err := g.auth.ResolveMCP(ctx)
		if err != nil {
			return mcpAccessFailure(err), nil
		}
		if err := access.AuthorizeTool(request.Params.Name); err != nil {
			return mcpAccessFailure(err), nil
		}
		return next(ctx, request)
	}
}

func mcpAccessFailure(err error) *mcp.CallToolResult {
	var failure *apierrors.Error
	if stderrors.As(err, &failure) {
		return mcpFailure(failure.Code, failure.Reason, failure.Error(), nil)
	}
	return mcpFailure(http.StatusInternalServerError, "base.unknown", "MCP operation failed", nil)
}

func mcpFailure(status int, reason, message string, data any) *mcp.CallToolResult {
	payload := map[string]any{"error": map[string]any{"http_status": status, "server_reason": reason, "message": message, "data": data}}
	result := mcpStructured(payload)
	result.IsError = true
	return result
}

func mcpStructured(payload any) *mcp.CallToolResult {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("Cannot encode MCP result: %s", err))
	}
	return mcp.NewToolResultStructured(payload, string(encoded))
}
