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
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/apache/answer/internal/schema/mcp_tools"
	"github.com/apache/answer/internal/service/embedding"
	"github.com/sashabaranov/go-openai"
)

func TestProcessAIStreamToolCallOrder(t *testing.T) {
	for _, finish := range []string{"tool_calls", "EOF"} {
		t.Run(finish, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				for _, index := range []int{2, 1, 0} {
					if _, err := fmt.Fprintf(w, `data: {"choices":[{"delta":{"tool_calls":[{"index":%d,"id":"call_%d","type":"function","function":{"name":"get_questions","arguments":"{}"}}]}}]}`+"\n\n", index, index); err != nil {
						t.Errorf("write tool call chunk: %v", err)
						return
					}
				}
				if finish == "tool_calls" {
					if _, err := fmt.Fprint(w, `data: {"choices":[{"delta":{},"finish_reason":"tool_calls"}]}`+"\n\n"); err != nil {
						t.Errorf("write finish reason: %v", err)
						return
					}
				}
				if _, err := fmt.Fprint(w, "data: [DONE]\n\n"); err != nil {
					t.Errorf("write stream terminator: %v", err)
					return
				}
			}))
			defer server.Close()

			config := openai.DefaultConfig("test")
			config.BaseURL = server.URL
			client := openai.NewClientWithConfig(config)
			req := openai.ChatCompletionRequest{Model: "test", Stream: true}
			calls, _, _, _, _ := (&AIController{}).processAIStream(
				nil, httptest.NewRecorder(), "id", req.Model, client, req, nil)

			if len(calls) != 3 {
				t.Fatalf("got %d calls, want 3", len(calls))
			}
			for i, call := range calls {
				if want := fmt.Sprintf("call_%d", i); call.ID != want {
					t.Errorf("call %d: got %q, want %q", i, call.ID, want)
				}
			}
		})
	}
}

func toolNames(c *AIController, includeSemanticSearch bool) map[string]bool {
	tools := c.buildOpenAITools(mcp_tools.MCPToolsList, includeSemanticSearch)
	names := make(map[string]bool, len(tools))
	for _, t := range tools {
		names[t.Function.Name] = true
	}
	return names
}

func TestBuildOpenAIToolsIncludesSemanticSearch(t *testing.T) {
	c := &AIController{}
	names := toolNames(c, true)
	if !names[semanticSearchToolName] {
		t.Fatalf("semantic_search should be advertised when a vector search plugin is available: %v", names)
	}
	if len(names) != len(mcp_tools.MCPToolsList) {
		t.Fatalf("expect %d tools, got %d", len(mcp_tools.MCPToolsList), len(names))
	}
}

func TestBuildOpenAIToolsExcludesSemanticSearch(t *testing.T) {
	c := &AIController{}
	names := toolNames(c, false)
	if names[semanticSearchToolName] {
		t.Fatalf("semantic_search must not be advertised without a vector search plugin")
	}
	if len(names) != len(mcp_tools.MCPToolsList)-1 {
		t.Fatalf("expect %d tools, got %d", len(mcp_tools.MCPToolsList)-1, len(names))
	}
	if !names["get_questions"] || !names["get_user"] {
		t.Fatalf("other MCP tools must remain advertised: %v", names)
	}
}

func TestStripSemanticSearchLine(t *testing.T) {
	prompt := "You are an assistant.\n- get_questions: search questions\n- semantic_search: search by meaning\n- get_user: search users\n"
	got := stripSemanticSearchLine(prompt)
	if strings.Contains(got, "semantic_search") {
		t.Fatalf("semantic_search line not stripped: %q", got)
	}
	if !strings.Contains(got, "get_questions") || !strings.Contains(got, "get_user") {
		t.Fatalf("unrelated lines were dropped: %q", got)
	}
	if !strings.HasPrefix(got, "You are an assistant.\n") {
		t.Fatalf("leading lines must be kept: %q", got)
	}
}

func TestAdaptPromptToCapabilitiesStripsWhenUnavailable(t *testing.T) {
	// In tests no VectorSearch plugin is registered, so semantic search is
	// unavailable and the prompt must be adapted.
	c := &AIController{mcpController: &MCPController{embeddingService: &embedding.EmbeddingService{}}}
	prompt := "intro\n- semantic_search: search by meaning\noutro\n"
	got := c.adaptPromptToCapabilities(prompt)
	if strings.Contains(got, "semantic_search") {
		t.Fatalf("expected semantic_search line removed: %q", got)
	}
	if !strings.Contains(got, "intro") || !strings.Contains(got, "outro") {
		t.Fatalf("other content must be preserved: %q", got)
	}
}
