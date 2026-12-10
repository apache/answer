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
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"

	"github.com/apache/answer/internal/base/middleware"
	"github.com/apache/answer/internal/base/operation"
	pat "github.com/apache/answer/internal/service/personal_access_token"
)

// mcpRESTDispatcher executes existing guarded REST operations in process.
// This includes the normal auth, permission, CAPTCHA, review and rate-limit
// path; it creates no network hop and does not synthesize a browser session.
type mcpRESTDispatcher struct {
	handler http.Handler
	prefix  string
}

type mcpActionResponse struct {
	Code    int             `json:"code"`
	Reason  string          `json:"reason"`
	Message string          `json:"msg"`
	Data    json.RawMessage `json:"data"`
}

type mcpResponseWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (w *mcpResponseWriter) Header() http.Header { return w.header }
func (w *mcpResponseWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
}
func (w *mcpResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(p)
}

func (d mcpRESTDispatcher) execute(ctx context.Context, method, path string, body any, preview bool) (*mcpActionResponse, error) {
	metadata, ok := middleware.MCPRequestFromContext(ctx)
	if !ok {
		return nil, fmt.Errorf("missing MCP request identity")
	}
	var payload bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&payload).Encode(body); err != nil {
			return nil, err
		}
	}
	if preview {
		ctx = operation.WithPreview(ctx)
	}
	request, err := http.NewRequestWithContext(ctx, method, "http://answer.internal"+d.prefix+path, &payload)
	if err != nil {
		return nil, err
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	// Legacy instance keys retain public read semantics; they are never
	// converted into the administrator who created the key.
	if strings.HasPrefix(metadata.Credential, pat.TokenPrefix) {
		request.Header.Set("Authorization", "Bearer "+metadata.Credential)
	}
	request.Header.Set("User-Agent", metadata.UserAgent)
	request.Header.Set("Accept-Language", metadata.Language)
	request.RequestURI = request.URL.RequestURI()
	request.RemoteAddr = net.JoinHostPort(metadata.ClientIP, "0")
	writer := &mcpResponseWriter{header: make(http.Header)}
	d.handler.ServeHTTP(writer, request)
	result := &mcpActionResponse{}
	if err := json.Unmarshal(writer.body.Bytes(), result); err != nil {
		return nil, fmt.Errorf("invalid action response: %w", err)
	}
	result.Code = writer.status
	return result, nil
}
