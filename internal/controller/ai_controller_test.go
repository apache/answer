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
	"testing"

	"github.com/sashabaranov/go-openai"
	"github.com/stretchr/testify/assert"
)

func TestProcessAIStreamToolCalls(t *testing.T) {
	const first = `{"id":"call_1","type":"function","function":{"name":"get_user","arguments":"{\"id\":1}"}}`
	const second = `{"id":"call_2","type":"function","function":{"name":"get_tags","arguments":"{}"}}`

	tests := []struct {
		name   string
		deltas []string
	}{
		{"index in every delta", []string{
			`{"index":0,"id":"call_1","type":"function","function":{"name":"get_user","arguments":""}}`,
			`{"index":0,"function":{"arguments":"{\"id\":1}"}}`,
			`{"index":1,"id":"call_2","type":"function","function":{"name":"get_tags","arguments":"{}"}}`,
		}},
		{"no index, one chunk", []string{first + "," + second}},
		{"no index, a chunk for each call", []string{first, second}},
		{"no index, arguments in parts", []string{
			`{"id":"call_1","type":"function","function":{"name":"get_user","arguments":"{\"id\":"}}`,
			`{"function":{"arguments":"1}"}}`,
			second,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				for _, delta := range tt.deltas {
					_, _ = fmt.Fprintf(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[%s]}}]}\n\n", delta)
				}
				_, _ = fmt.Fprint(w, "data: {\"choices\":[{\"index\":0,\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
			}))
			defer server.Close()

			config := openai.DefaultConfig("")
			config.BaseURL = server.URL
			toolCalls, _, finished, _, _ := (&AIController{}).processAIStream(
				nil, httptest.NewRecorder(), "id", "model", openai.NewClientWithConfig(config),
				openai.ChatCompletionRequest{Model: "model"}, nil)

			assert.False(t, finished)
			got := make(map[string]string)
			for _, toolCall := range toolCalls {
				got[toolCall.ID+" "+toolCall.Function.Name] = toolCall.Function.Arguments
			}
			assert.Equal(t, map[string]string{"call_1 get_user": `{"id":1}`, "call_2 get_tags": "{}"}, got)
		})
	}
}
