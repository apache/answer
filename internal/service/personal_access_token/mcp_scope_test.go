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

package personal_access_token

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMCPScopesDoNotBroadenExistingDelegation(t *testing.T) {
	for tool, scope := range map[string]string{
		"ask_question": ScopeQuestionCreate, "post_answer": ScopeAnswerCreate,
		"vote_up": ScopeVoteWrite, "vote_down": ScopeVoteWrite,
		"add_comment": ScopeCommentCreate, "get_reactions": ScopeReactionRead,
		"add_or_remove_reaction": ScopeReactionWrite, "update_question": ScopeQuestionUpdate,
		"update_answer": ScopeAnswerUpdate, "accept_answer": ScopeAnswerAccept,
	} {
		allowed, _ := AuthorizeTool(tool, []string{scope})
		require.True(t, allowed, tool)
		allowed, _ = AuthorizeTool(tool, []string{ScopeQuestionRead})
		require.False(t, allowed, tool)
	}
	allowed, _ := AuthorizeTool("update_question", []string{ScopeQuestionCreate})
	require.False(t, allowed)
	allowed, _ = AuthorizeTool("add_or_remove_reaction", []string{ScopeVoteWrite})
	require.False(t, allowed)
	allowed, _ = AuthorizeTool("remove_question", []string{ScopeQuestionUpdate})
	require.False(t, allowed)
	allowed, _ = AuthorizeRoute(http.MethodPost, "/answer/api/v1/mcp/message", []string{ScopeQuestionCreate})
	require.False(t, allowed, "a shared POST transport cannot stand in for per-tool authority")
	allowed, _ = AuthorizeRoute(http.MethodPost, "/answer/api/v1/mcp", []string{ScopeQuestionCreate})
	require.False(t, allowed, "a shared Streamable HTTP transport cannot stand in for per-tool authority")
}

// A token delegates operations, independent of the transport used to call them.
func TestPATPermissionsApplyToRESTAndMCP(t *testing.T) {
	tests := []struct {
		tool, method, path, scope string
	}{
		{"get_question_detail", http.MethodGet, "/question/info", ScopeQuestionRead},
		{"get_questions", http.MethodGet, "/question/page", ScopeQuestionRead},
		{"get_answers_by_question_id", http.MethodGet, "/answer/page", ScopeAnswerRead},
		{"get_comments", http.MethodGet, "/comment/page", ScopeCommentRead},
		{"get_user", http.MethodGet, "/personal/user/info", ScopeUserRead},
		{"get_reactions", http.MethodGet, "/meta/reaction", ScopeReactionRead},
		{"ask_question", http.MethodPost, "/question", ScopeQuestionCreate},
		{"post_answer", http.MethodPost, "/answer", ScopeAnswerCreate},
		{"update_question", http.MethodPut, "/question", ScopeQuestionUpdate},
		{"update_answer", http.MethodPut, "/answer", ScopeAnswerUpdate},
		{"accept_answer", http.MethodPost, "/answer/acceptance", ScopeAnswerAccept},
		{"add_comment", http.MethodPost, "/comment", ScopeCommentCreate},
		{"vote_up", http.MethodPost, "/vote/up", ScopeVoteWrite},
		{"vote_down", http.MethodPost, "/vote/down", ScopeVoteWrite},
		{"add_or_remove_reaction", http.MethodPut, "/meta/reaction", ScopeReactionWrite},
	}
	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			for scope := range allowedScopes {
				scopes := []string{scope}
				rest, _ := AuthorizeRoute(tt.method, "/answer/api/v1"+tt.path, scopes)
				mcp, _ := AuthorizeTool(tt.tool, scopes)
				expected := scope == tt.scope
				require.Equal(t, expected, rest, "REST with %s", scope)
				require.Equal(t, expected, mcp, "MCP with %s", scope)
			}
			rest, _ := AuthorizeRoute(tt.method, tt.path, nil)
			mcp, _ := AuthorizeTool(tt.tool, nil)
			require.False(t, rest)
			require.False(t, mcp)
		})
	}
}

func TestMCPCompositeAndTagReadPermissions(t *testing.T) {
	for _, tool := range []string{"get_tags", "get_tag_detail"} {
		for scope := range allowedScopes {
			allowed, _ := AuthorizeTool(tool, []string{scope})
			require.Equal(t, scope == ScopeQuestionRead || scope == ScopeQuestionCreate, allowed, "%s with %s", tool, scope)
		}
	}
	// Semantic search includes questions, answers and nested comments.
	for _, scopes := range [][]string{nil, {ScopeQuestionRead}, {ScopeAnswerRead}, {ScopeQuestionRead, ScopeAnswerRead}} {
		allowed, _ := AuthorizeTool("semantic_search", scopes)
		require.False(t, allowed)
	}
	allowed, _ := AuthorizeTool("semantic_search", []string{ScopeQuestionRead, ScopeAnswerRead, ScopeCommentRead})
	require.True(t, allowed)
}
