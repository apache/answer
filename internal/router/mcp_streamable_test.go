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

package router

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/controller"
	"github.com/gin-gonic/gin"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// mcpTestGroupPath mirrors the group internal/base/server/http.go hands to
// RegisterMCPRouter. These tests exercise the transport wiring without a database;
// the integration tests cover authenticated discovery and calls.
const mcpTestGroupPath = "/answer/api/v1"

type mcpJSONRPCResponse struct {
	Result struct {
		ServerInfo struct {
			Name string `json:"name"`
		} `json:"serverInfo"`
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
	} `json:"result"`
}

func newMCPTestEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	s := server.NewMCPServer(constant.MCPServerName, constant.MCPServerVersion)
	addMCPTools(s, &controller.MCPController{}, false)
	registerMCPTransports(engine.Group(mcpTestGroupPath), s, func(h http.Handler) http.Handler { return h })
	return engine
}

// postMCP sends a JSON-RPC message the way an MCP client does: JSON body, both
// response media types accepted, and the session id on every call after
// initialize.
func postMCP(t *testing.T, engine *gin.Engine, path, sessionID string, message map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(message)
	if err != nil {
		t.Fatalf("marshal %v: %v", message["method"], err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if sessionID != "" {
		req.Header.Set(server.HeaderKeySessionID, sessionID)
	}
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, req)
	return recorder
}

func TestRegisterMCPRouterServesStreamableHTTP(t *testing.T) {
	engine := newMCPTestEngine()
	endpoint := mcpTestGroupPath + "/mcp"

	initialize := postMCP(t, engine, endpoint, "", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"protocolVersion": "2025-03-26",
			"capabilities":    map[string]any{},
			"clientInfo":      map[string]any{"name": "answer-router-test", "version": "0"},
		},
	})
	if initialize.Code != http.StatusOK {
		t.Fatalf("initialize status = %d, want %d: %s", initialize.Code, http.StatusOK, initialize.Body.String())
	}
	sessionID := initialize.Header().Get(server.HeaderKeySessionID)
	if sessionID != "" {
		t.Fatalf("stateless initialize returned a session ID: %q", sessionID)
	}

	var initResponse mcpJSONRPCResponse
	if err := json.Unmarshal(initialize.Body.Bytes(), &initResponse); err != nil {
		t.Fatalf("decode initialize response: %v", err)
	}
	if initResponse.Result.ServerInfo.Name != constant.MCPServerName {
		t.Fatalf("initialize serverInfo.name = %q, want %q", initResponse.Result.ServerInfo.Name, constant.MCPServerName)
	}

	initialized := postMCP(t, engine, endpoint, sessionID, map[string]any{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	if initialized.Code != http.StatusAccepted {
		t.Fatalf("notifications/initialized status = %d, want %d", initialized.Code, http.StatusAccepted)
	}

	list := postMCP(t, engine, endpoint, sessionID, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
	})
	if list.Code != http.StatusOK {
		t.Fatalf("tools/list status = %d, want %d: %s", list.Code, http.StatusOK, list.Body.String())
	}
	var listResponse mcpJSONRPCResponse
	if err := json.Unmarshal(list.Body.Bytes(), &listResponse); err != nil {
		t.Fatalf("decode tools/list response: %v", err)
	}
	got := make(map[string]bool, len(listResponse.Result.Tools))
	for _, tool := range listResponse.Result.Tools {
		got[tool.Name] = true
	}
	for _, want := range []string{
		"get_questions",
		"get_question_detail",
		"get_answers_by_question_id",
		"get_comments",
		"get_tags",
		"get_tag_detail",
		"get_user",
	} {
		if !got[want] {
			t.Fatalf("streamable HTTP tools/list is missing %q: %v", want, listResponse.Result.Tools)
		}
	}
}

func TestRegisterMCPRouterKeepsLegacySSETransport(t *testing.T) {
	engine := newMCPTestEngine()

	// The legacy message endpoint answers with its own invalid-params error, so a
	// 400 carrying that message proves the route is still wired to the SSE server
	// rather than to the new handler or a gin 404.
	message := postMCP(t, engine, mcpTestGroupPath+"/mcp/message", "", map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "ping",
	})
	if message.Code != http.StatusBadRequest {
		t.Fatalf("legacy message endpoint status = %d, want %d", message.Code, http.StatusBadRequest)
	}
	if !strings.Contains(message.Body.String(), "Missing sessionId") {
		t.Fatalf("legacy message endpoint answered %q, want its own missing session id error", message.Body.String())
	}

	var sseRegistered bool
	for _, route := range engine.Routes() {
		if route.Method == http.MethodGet && route.Path == mcpTestGroupPath+"/mcp/sse" {
			sseRegistered = true
		}
	}
	if !sseRegistered {
		t.Fatal("GET " + mcpTestGroupPath + "/mcp/sse is no longer registered")
	}
}

// Initializing and disconnecting repeatedly must not accumulate sessions in the
// shared MCP server, even when the client never opens a GET notification stream.
func TestMCPStreamableHTTPDoesNotRetainSessions(t *testing.T) {
	registered := 0
	hooks := &server.Hooks{}
	hooks.AddOnRegisterSession(func(context.Context, server.ClientSession) { registered++ })
	s := server.NewMCPServer("test", "1.0.0", server.WithHooks(hooks))
	engine := gin.New()
	engine.Any("/mcp", gin.WrapH(newMCPStreamableHTTPServer(s)))
	for i := range 20 {
		initialize := postMCP(t, engine, "/mcp", "", map[string]any{
			"jsonrpc": "2.0", "id": i + 1, "method": "initialize",
			"params": map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{},
				"clientInfo":      map[string]any{"name": "test", "version": "1"},
			},
		})
		if initialize.Code != http.StatusOK {
			t.Fatalf("initialize status = %d: %s", initialize.Code, initialize.Body.String())
		}
		request := httptest.NewRequest(http.MethodDelete, "/mcp", nil)
		request.Header.Set(server.HeaderKeySessionID, initialize.Header().Get(server.HeaderKeySessionID))
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("DELETE status = %d", recorder.Code)
		}
	}
	if registered != 0 {
		t.Fatalf("stateless transport registered %d persistent sessions", registered)
	}
}

func TestMCPStreamableHTTPDisablesNotificationStream(t *testing.T) {
	engine := newMCPTestEngine()
	ctx, cancel := context.WithCancel(context.Background())
	// An accidental long-lived stream must not hang the regression test.
	cancel()
	request := httptest.NewRequest(http.MethodGet, mcpTestGroupPath+"/mcp", nil).WithContext(ctx)
	request.Header.Set("Accept", "text/event-stream")
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want %d", recorder.Code, http.StatusMethodNotAllowed)
	}
}

func TestMCPStreamableHTTPClientRoundTrip(t *testing.T) {
	host := httptest.NewServer(newMCPTestEngine())
	defer host.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := client.NewStreamableHttpClient(host.URL + mcpTestGroupPath + "/mcp")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	initialize := mcp.InitializeRequest{}
	initialize.Params.ProtocolVersion = "2025-03-26"
	initialize.Params.ClientInfo = mcp.Implementation{Name: "answer-test", Version: "1"}
	if _, err := c.Initialize(ctx, initialize); err != nil {
		t.Fatal(err)
	}
	tools, err := c.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if len(tools.Tools) < len(basicMCPToolNames) {
		t.Fatalf("missing tools: %v", tools.Tools)
	}
	call := mcp.CallToolRequest{}
	call.Params.Name = "get_answers_by_question_id"
	// The real handler returns an empty result for a missing question ID without
	// needing database dependencies; this still exercises the full transport.
	call.Params.Arguments = map[string]any{}
	result, err := c.CallTool(ctx, call)
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || len(result.Content) != 1 {
		t.Fatalf("unexpected result: %+v", result)
	}
	text, ok := result.Content[0].(mcp.TextContent)
	if !ok || text.Text != "[]" {
		t.Fatalf("unexpected content: %+v", result.Content)
	}
}
