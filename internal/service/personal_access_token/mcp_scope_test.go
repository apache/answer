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
}
