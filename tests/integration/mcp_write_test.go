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

package integration_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/base/data"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	pat "github.com/apache/answer/internal/service/personal_access_token"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/stretchr/testify/require"
)

func newMCPFixtureClient(t *testing.T, api *patHTTPFixture, credential string, streamable bool) *client.Client {
	t.Helper()
	headers := map[string]string{"Authorization": credential}
	var connection *client.Client
	var err error
	if streamable {
		connection, err = client.NewStreamableHttpClient(api.url+"/answer/api/v1/mcp", transport.WithHTTPHeaders(headers))
	} else {
		connection, err = client.NewSSEMCPClient(api.url+constant.MCPSSEPath, client.WithHeaders(headers))
	}
	require.NoError(t, err)
	t.Cleanup(func() { _ = connection.Close() })
	require.NoError(t, connection.Start(t.Context()))
	_, err = connection.Initialize(t.Context(), mcp.InitializeRequest{Params: mcp.InitializeParams{
		ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION, ClientInfo: mcp.Implementation{Name: "answer-test", Version: "1"},
	}})
	require.NoError(t, err)
	return connection
}

func callMCPFixture(t *testing.T, connection *client.Client, name string, args map[string]any, errorStatus int) map[string]any {
	t.Helper()
	request := mcp.CallToolRequest{}
	request.Params.Name, request.Params.Arguments = name, args
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	result, err := connection.CallTool(ctx, request)
	require.NoError(t, err, "%s", name)
	require.Equal(t, errorStatus != 0, result.IsError, "%s: %+v", name, result.Content)
	encoded, err := json.Marshal(result.StructuredContent)
	require.NoError(t, err)
	var payload map[string]any
	require.NoError(t, json.Unmarshal(encoded, &payload))
	if errorStatus != 0 {
		require.EqualValues(t, errorStatus, payload["error"].(map[string]any)["http_status"], "%s", name)
	}
	return payload
}

func TestMCPUserWrites(t *testing.T) {
	api := newPATHTTPFixture(t)
	adminSession, memberSession := api.login(t, "admin@example.test"), api.login(t, "member@example.test")
	var security schema.SiteSecurityReq
	api.request(t, http.MethodGet, "/answer/admin/api/siteinfo/security", adminSession, nil, http.StatusOK, &security)
	security.PersonalAccessTokensEnabled = true
	api.request(t, http.MethodPut, "/answer/admin/api/siteinfo/security", adminSession, security, http.StatusOK, nil)
	config := schema.SiteMCPReq{Enabled: true, Writable: true}
	api.request(t, http.MethodPut, "/answer/admin/api/mcp-config", adminSession, config, http.StatusOK, nil)
	all := []string{pat.ScopeQuestionRead, pat.ScopeQuestionCreate, pat.ScopeAnswerRead, pat.ScopeAnswerCreate,
		pat.ScopeVoteWrite, pat.ScopeQuestionUpdate, pat.ScopeAnswerUpdate, pat.ScopeAnswerAccept,
		pat.ScopeCommentRead, pat.ScopeCommentCreate, pat.ScopeReactionRead, pat.ScopeReactionWrite, pat.ScopeUserRead}
	create := func(session string, scopes []string) schema.PersonalAccessTokenCreateResp {
		t.Helper()
		var token schema.PersonalAccessTokenCreateResp
		api.request(t, http.MethodPost, "/answer/api/v1/personal-access-tokens", session, schema.PersonalAccessTokenCreateReq{
			Name: "mcp-test", Scopes: scopes, ExpiresAt: time.Now().Add(time.Hour).Unix(),
		}, http.StatusOK, &token)
		return token
	}
	adminPAT, memberPAT := create(adminSession, all), create(memberSession, all)
	admin := newMCPFixtureClient(t, api, "Bearer "+adminPAT.Token, true)
	member := newMCPFixtureClient(t, api, "Bearer "+memberPAT.Token, false)
	tools, err := admin.ListTools(t.Context(), mcp.ListToolsRequest{})
	require.NoError(t, err)
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, name := range constant.MCPWriteTools {
		require.True(t, names[name], name)
	}
	require.True(t, names["get_question_detail"])
	require.False(t, names["semantic_search"])
	require.False(t, names["remove_question"])
	require.False(t, names["close_question"])
	var legacyReaders []*client.Client
	for i, scope := range []string{"read-only", "global"} {
		var key schema.AddAPIKeyResp
		api.request(t, http.MethodPost, "/answer/admin/api/api-key", adminSession,
			schema.AddAPIKeyReq{Description: "MCP read fixture", Scope: scope}, http.StatusOK, &key)
		connection := newMCPFixtureClient(t, api, key.AccessKey, i%2 == 0)
		legacyReaders = append(legacyReaders, connection)
		listed, err := connection.ListTools(t.Context(), mcp.ListToolsRequest{})
		require.NoError(t, err)
		for _, tool := range listed.Tools {
			write, _ := constant.MCPToolKind(tool.Name)
			require.False(t, write, "instance keys must not discover write tools")
		}
		request := mcp.CallToolRequest{}
		request.Params.Name, request.Params.Arguments = "get_tags", map[string]any{"tag_name": "pat-fixture"}
		result, err := connection.CallTool(t.Context(), request)
		require.NoError(t, err)
		require.False(t, result.IsError)
		callMCPFixture(t, connection, "ask_question", map[string]any{"title": "Legacy keys cannot write", "content": "A legacy site key must never acquire a user's identity.", "tags": []string{"pat-fixture"}}, http.StatusForbidden)
	}
	hijack, err := http.NewRequestWithContext(t.Context(), http.MethodPost, client.GetEndpoint(member).String(), strings.NewReader(`{"jsonrpc":"2.0","id":99,"method":"ping"}`))
	require.NoError(t, err)
	hijack.Header.Set("Authorization", "Bearer "+adminPAT.Token)
	hijack.Header.Set("Content-Type", "application/json")
	response, err := api.client.Do(hijack)
	require.NoError(t, err)
	require.Equal(t, http.StatusForbidden, response.StatusCode)
	require.NoError(t, response.Body.Close())
	db, err := data.NewDB(false, &data.Database{Driver: "sqlite3", Connection: api.database})
	require.NoError(t, err)
	defer func() { require.NoError(t, db.Close()) }()
	snapshot := func() map[string]int64 {
		t.Helper()
		result := map[string]int64{}
		for name, bean := range map[string]any{"questions": new(entity.Question), "answers": new(entity.Answer),
			"tags": new(entity.Tag), "activity": new(entity.Activity), "reviews": new(entity.Review),
			"notifications": new(entity.Notification), "revisions": new(entity.Revision)} {
			count, err := db.Count(bean)
			require.NoError(t, err)
			result[name] = count
		}
		return result
	}
	before := snapshot()
	preview := callMCPFixture(t, member, "ask_question", map[string]any{
		"title": "How can MCP preserve existing user permissions?", "content": "A dry run must validate tags and permissions without creating rows or notifications.",
		"tags": []string{"pat-fixture", "mcp-preview-new"}, "dry_run": true,
	}, 0)
	require.Equal(t, true, preview["dry_run"])
	require.Equal(t, true, preview["would_create_tags"])
	require.Equal(t, before, snapshot())
	var seed entity.Question
	_, err = db.Where("status = ?", entity.QuestionStatusAvailable).Get(&seed)
	require.NoError(t, err)
	require.NotEmpty(t, seed.ID)
	callMCPFixture(t, member, "post_answer", map[string]any{"question_id": seed.ID, "content": "Previewing an answer must not create content or revision history.", "dry_run": true}, 0)
	require.Equal(t, before, snapshot())
	_, err = db.ID(seed.ID).Cols("status").Update(&entity.Question{Status: entity.QuestionStatusClosed})
	require.NoError(t, err)
	callMCPFixture(t, member, "post_answer", map[string]any{"question_id": seed.ID, "content": "A closed target fails validation even during dry run.", "dry_run": true}, http.StatusBadRequest)
	require.Equal(t, before, snapshot())
	questionArgs := map[string]any{"title": "How can MCP preserve existing user permissions?", "content": "The owner should retain all existing visibility, reputation, rate-limit and moderation checks.", "tags": []string{"pat-fixture"}}
	_, err = db.ID("2").Cols("rank").Update(&entity.User{Rank: 0})
	require.NoError(t, err)
	callMCPFixture(t, member, "ask_question", questionArgs, http.StatusForbidden)
	_, err = db.ID("2").Cols("rank").Update(&entity.User{Rank: 10000})
	require.NoError(t, err)
	question := callMCPFixture(t, member, "ask_question", questionArgs, 0)
	questionID := question["id"].(string)
	require.NotEmpty(t, questionID)
	require.NotEmpty(t, question["url"])
	require.Equal(t, "published", question["moderation_status"])
	duplicate := callMCPFixture(t, member, "ask_question", questionArgs, 0)
	require.Equal(t, false, duplicate["created"])
	require.Equal(t, "duplicate_found", duplicate["moderation_status"])
	require.Equal(t, questionID, duplicate["id"])
	approvedDuplicate := map[string]any{"title": questionArgs["title"], "content": "An explicitly approved duplicate has a distinct body so ordinary replay protections remain in force.", "tags": []string{"pat-fixture"}, "allow_duplicate": true}
	proceeded := callMCPFixture(t, member, "ask_question", approvedDuplicate, 0)
	require.NotEqual(t, questionID, proceeded["id"])
	answer := callMCPFixture(t, admin, "post_answer", map[string]any{"question_id": questionID, "content": "MCP and REST share the same guarded actions while credentials remain user-bound."}, 0)
	answerID := answer["id"].(string)
	require.NotEmpty(t, answerID)
	require.True(t, strings.HasSuffix(answer["url"].(string), "/"+answerID), "%s", answer["url"])
	for _, direction := range []string{"up", "down"} {
		for connection, object := range map[*client.Client]struct{ id, kind string }{
			admin: {questionID, "question"}, member: {answerID, "answer"},
		} {
			callMCPFixture(t, connection, "vote_"+direction, map[string]any{"object_id": object.id, "object_type": object.kind}, 0)
			callMCPFixture(t, connection, "vote_"+direction, map[string]any{"object_id": object.id, "object_type": object.kind, "is_cancel": true}, 0)
		}
	}
	callMCPFixture(t, member, "vote_up", map[string]any{"object_id": questionID, "object_type": "question"}, http.StatusBadRequest)
	callMCPFixture(t, admin, "vote_up", map[string]any{"object_id": questionID, "object_type": "answer"}, http.StatusBadRequest)
	callMCPFixture(t, admin, "vote_up", map[string]any{"object_id": questionID, "object_type": "question", "dry_run": true}, http.StatusBadRequest)
	comment := callMCPFixture(t, member, "add_comment", map[string]any{"object_id": answerID, "content": "This comment was created through MCP."}, 0)
	require.NotEmpty(t, comment["id"])
	require.Equal(t, "published", comment["moderation_status"])
	require.Contains(t, comment["url"], "?commentId="+comment["id"].(string))
	callMCPFixture(t, admin, "add_comment", map[string]any{"object_id": questionID, "content": "A reply belongs to the same object.", "reply_to_comment_id": comment["id"]}, http.StatusBadRequest)
	callMCPFixture(t, admin, "add_comment", map[string]any{"object_id": answerID, "content": "A reply through the same guarded comment operation.", "reply_to_comment_id": comment["id"]}, 0)
	reactions := callMCPFixture(t, member, "get_reactions", map[string]any{"object_id": questionID}, 0)
	require.Len(t, reactions["available_emojis"], 3)
	for _, action := range []string{"activate", "deactivate"} {
		callMCPFixture(t, member, "add_or_remove_reaction", map[string]any{"object_id": questionID, "object_type": "question", "emoji": "heart", "action": action}, 0)
	}
	callMCPFixture(t, admin, "update_question", map[string]any{"id": questionID, "content": "An administrator still cannot use an own-only MCP edit to impersonate another author."}, http.StatusForbidden)
	api.request(t, http.MethodPut, "/answer/api/v1/question", "Bearer "+adminPAT.Token, map[string]any{
		"id": questionID, "title": questionArgs["title"], "content": "A PAT edit scope grants access to the author's own questions.",
		"tags": []map[string]string{{"slug_name": "pat-fixture", "display_name": "PAT fixture"}},
	}, http.StatusForbidden, nil)
	callMCPFixture(t, member, "update_answer", map[string]any{"id": answerID, "content": "Another author cannot edit this answer through MCP."}, http.StatusForbidden)
	revisions, err := db.Count(new(entity.Revision))
	require.NoError(t, err)
	callMCPFixture(t, member, "update_question", map[string]any{"id": questionID, "content": "Updated by the question owner, preserving its original title and tag selections.", "edit_summary": "Clarify the question"}, 0)
	callMCPFixture(t, admin, "update_answer", map[string]any{"id": answerID, "content": "Updated by the answer owner with normal version history.", "edit_summary": "Clarify the answer"}, 0)
	updated, err := db.Count(new(entity.Revision))
	require.NoError(t, err)
	require.Greater(t, updated, revisions)
	callMCPFixture(t, admin, "accept_answer", map[string]any{"question_id": questionID, "answer_id": answerID}, http.StatusForbidden)
	callMCPFixture(t, member, "accept_answer", map[string]any{"question_id": questionID, "answer_id": answerID}, 0)
	callMCPFixture(t, member, "ask_question", map[string]any{"title": "Identity must be server derived", "content": "An incoming user_id must never override the PAT owner.", "tags": []string{"pat-fixture"}, "user_id": "1"}, http.StatusBadRequest)
	limited := create(memberSession, []string{pat.ScopeQuestionRead, pat.ScopeAnswerRead})
	readClient := newMCPFixtureClient(t, api, "Bearer "+limited.Token, true)
	callMCPFixture(t, readClient, "post_answer", map[string]any{"question_id": questionID, "content": "A read-only PAT must not write."}, http.StatusForbidden)
	// Current owner state is re-evaluated even on an already-open session.
	_, err = db.ID("2").Cols("status").Update(&entity.User{Status: entity.UserStatusSuspended})
	require.NoError(t, err)
	blockedRequest := mcp.CallToolRequest{}
	blockedRequest.Params.Name, blockedRequest.Params.Arguments = "get_tags", map[string]any{"tag_name": "pat"}
	_, err = member.CallTool(t.Context(), blockedRequest)
	require.Error(t, err)
	_, err = db.ID("2").Cols("status").Update(&entity.User{Status: entity.UserStatusAvailable})
	require.NoError(t, err)
	callMCPFixture(t, member, "get_reactions", map[string]any{"object_id": questionID}, 0)

	config.Enabled = false
	api.request(t, http.MethodPut, "/answer/admin/api/mcp-config", adminSession, config, http.StatusOK, nil)
	_, err = admin.CallTool(t.Context(), blockedRequest)
	require.Error(t, err)
	config.Enabled = true
	api.request(t, http.MethodPut, "/answer/admin/api/mcp-config", adminSession, config, http.StatusOK, nil)
	callMCPFixture(t, admin, "get_reactions", map[string]any{"object_id": questionID}, 0)

	var expiring schema.PersonalAccessTokenCreateResp
	expires := time.Now().Add(4 * time.Second).Unix()
	api.request(t, http.MethodPost, "/answer/api/v1/personal-access-tokens", memberSession, schema.PersonalAccessTokenCreateReq{
		Name: "mcp-expiry", Scopes: all, ExpiresAt: expires,
	}, http.StatusOK, &expiring)
	expiryClient := newMCPFixtureClient(t, api, "Bearer "+expiring.Token, false)
	callMCPFixture(t, expiryClient, "get_reactions", map[string]any{"object_id": questionID}, 0)
	require.Eventually(t, func() bool {
		_, err := expiryClient.ListTools(t.Context(), mcp.ListToolsRequest{})
		return err != nil
	}, 6*time.Second, 100*time.Millisecond)

	api.request(t, http.MethodDelete, "/answer/api/v1/personal-access-tokens?id="+strconv.FormatInt(memberPAT.ID, 10), memberSession, nil, http.StatusOK, nil)
	request := mcp.CallToolRequest{}
	request.Params.Name, request.Params.Arguments = "get_tags", map[string]any{"tag_name": "pat"}
	_, err = member.CallTool(t.Context(), request)
	require.Error(t, err)
	security.PersonalAccessTokensEnabled = false
	api.request(t, http.MethodPut, "/answer/admin/api/siteinfo/security", adminSession, security, http.StatusOK, nil)
	_, err = admin.CallTool(t.Context(), request)
	require.Error(t, err)
	for _, legacy := range legacyReaders {
		result, err := legacy.CallTool(t.Context(), request)
		require.NoError(t, err)
		require.False(t, result.IsError, "PAT disabling must not turn off instance-key reads")
	}
}

func TestMCPPATPermissionParity(t *testing.T) {
	api := newPATHTTPFixture(t)
	// Exercise an upgraded site's persisted configuration without the write setting.
	db, err := data.NewDB(false, &data.Database{Driver: "sqlite3", Connection: api.database})
	require.NoError(t, err)
	updated, err := db.Where("type = ?", constant.SiteTypeMCP).Cols("content").Update(&entity.SiteInfo{Content: `{"enabled":true}`})
	require.NoError(t, err)
	require.EqualValues(t, 1, updated)
	require.NoError(t, db.Close())
	adminSession, memberSession := api.login(t, "admin@example.test"), api.login(t, "member@example.test")
	var security schema.SiteSecurityReq
	api.request(t, http.MethodGet, "/answer/admin/api/siteinfo/security", adminSession, nil, http.StatusOK, &security)
	security.PersonalAccessTokensEnabled = true
	api.request(t, http.MethodPut, "/answer/admin/api/siteinfo/security", adminSession, security, http.StatusOK, nil)
	var config map[string]any
	api.request(t, http.MethodGet, "/answer/admin/api/mcp-config", adminSession, nil, http.StatusOK, &config)
	require.Equal(t, true, config["enabled"])
	require.Equal(t, false, config["writable"])
	for _, removed := range []string{"tools", "available_tools", "enabled_capabilities"} {
		require.NotContains(t, config, removed)
	}
	assertToolNames := func(connection *client.Client, expectedTools []string) {
		t.Helper()
		listed, err := connection.ListTools(t.Context(), mcp.ListToolsRequest{})
		require.NoError(t, err)
		names := []string{}
		for _, tool := range listed.Tools {
			names = append(names, tool.Name)
		}
		require.ElementsMatch(t, expectedTools, names)
	}
	tokenClient := func(session string, scopes, expectedTools []string, streamable bool) (string, *client.Client) {
		t.Helper()
		var token schema.PersonalAccessTokenCreateResp
		api.request(t, http.MethodPost, "/answer/api/v1/personal-access-tokens", session, schema.PersonalAccessTokenCreateReq{
			Name: "transport-parity", Scopes: scopes, ExpiresAt: time.Now().Add(time.Hour).Unix(),
		}, http.StatusOK, &token)
		bearer := "Bearer " + token.Token
		connection := newMCPFixtureClient(t, api, bearer, streamable)
		assertToolNames(connection, expectedTools)
		return bearer, connection
	}
	readTool := func(connection *client.Client, tool string, args map[string]any) string {
		t.Helper()
		request := mcp.CallToolRequest{}
		request.Params.Name, request.Params.Arguments = tool, args
		result, err := connection.CallTool(t.Context(), request)
		require.NoError(t, err)
		require.False(t, result.IsError, "%s: %+v", tool, result.Content)
		encoded, err := json.Marshal(result.Content)
		require.NoError(t, err)
		return string(encoded)
	}
	questionReadTools := []string{"get_question_detail", "get_questions", "get_tags", "get_tag_detail"}
	questionBearer, questions := tokenClient(memberSession,
		[]string{pat.ScopeQuestionRead, pat.ScopeQuestionCreate, pat.ScopeQuestionUpdate},
		questionReadTools, true)
	callMCPFixture(t, questions, "ask_question", nil, http.StatusForbidden)
	questionBody := map[string]any{
		"title":   "How do PAT scopes apply consistently across transports?",
		"content": "The same question permissions should authorize both REST endpoints and MCP tools.",
		"tags":    []map[string]string{{"slug_name": "pat-fixture", "display_name": "PAT fixture"}},
	}
	var restQuestion struct {
		ID string `json:"id"`
	}
	api.request(t, http.MethodPost, "/answer/api/v1/question", questionBearer, questionBody, http.StatusOK, &restQuestion)
	require.NotEmpty(t, restQuestion.ID)
	api.request(t, http.MethodGet, "/answer/api/v1/question/info?id="+restQuestion.ID, questionBearer, nil, http.StatusOK, nil)
	require.Contains(t, readTool(questions, "get_questions", map[string]any{}), restQuestion.ID)
	require.Contains(t, readTool(questions, "get_question_detail", map[string]any{"question_id": restQuestion.ID}), restQuestion.ID)
	// A site-wide opt-in makes scoped write tools available to the existing client.
	api.request(t, http.MethodPut, "/answer/admin/api/mcp-config", adminSession, map[string]any{
		"enabled": true, "writable": true, "tools": map[string]bool{"ask_question": false},
	}, http.StatusOK, nil)
	assertToolNames(questions, []string{"get_question_detail", "get_questions", "get_tags", "get_tag_detail", "ask_question", "update_question"})
	mcpQuestion := callMCPFixture(t, questions, "ask_question", map[string]any{
		"title":   "Can an existing question-scoped PAT publish after MCP write opt-in?",
		"content": "An existing personal access token retains its scopes when the administrator enables MCP write tools.",
		"tags":    []string{"pat-fixture"},
	}, 0)
	questionID := mcpQuestion["id"].(string)
	require.NotEmpty(t, questionID)
	api.request(t, http.MethodPut, "/answer/api/v1/question", questionBearer, map[string]any{
		"id": restQuestion.ID, "title": questionBody["title"], "tags": questionBody["tags"],
		"content": "The question owner edits this content through REST using the same scoped PAT.", "edit_summary": "REST edit",
	}, http.StatusOK, nil)
	callMCPFixture(t, questions, "update_question", map[string]any{
		"id": questionID, "content": "The question owner edits this content through MCP using the same scoped PAT.", "edit_summary": "MCP edit",
	}, 0)
	api.request(t, http.MethodPost, "/answer/api/v1/answer", questionBearer, map[string]string{
		"question_id": questionID, "content": "A question-only token cannot create an answer.",
	}, http.StatusForbidden, nil)
	callMCPFixture(t, questions, "post_answer", map[string]any{
		"question_id": questionID, "content": "A question-only token cannot create an answer.",
	}, http.StatusForbidden)

	answerBearer, answers := tokenClient(adminSession,
		[]string{pat.ScopeAnswerRead, pat.ScopeAnswerCreate, pat.ScopeAnswerUpdate},
		[]string{"get_answers_by_question_id", "post_answer", "update_answer"},
		false)
	var restAnswer schema.GetAnswerInfoResp
	api.request(t, http.MethodPost, "/answer/api/v1/answer", answerBearer, map[string]string{
		"question_id": restQuestion.ID, "content": "ANSWER_SCOPE_ONLY_REST: an answer-only PAT can publish through the REST API.",
	}, http.StatusOK, &restAnswer)
	require.NotNil(t, restAnswer.Info)
	mcpAnswer := callMCPFixture(t, answers, "post_answer", map[string]any{
		"question_id": questionID, "content": "ANSWER_SCOPE_ONLY_MCP: an answer-only PAT can publish through MCP too.",
	}, 0)
	answerID := mcpAnswer["id"].(string)
	api.request(t, http.MethodGet, "/answer/api/v1/answer/info?id="+answerID, answerBearer, nil, http.StatusOK, nil)
	require.Contains(t, readTool(answers, "get_answers_by_question_id", map[string]any{"question_id": questionID}), answerID)
	// User-supplied search operators must not turn a question tool into an answer read.
	search := readTool(questions, "get_questions", map[string]any{"keyword": "is:answer"})
	require.NotContains(t, search, "ANSWER_SCOPE_ONLY")
	require.Contains(t, search, questionID)
	api.request(t, http.MethodPut, "/answer/api/v1/answer", answerBearer, map[string]string{
		"id": restAnswer.Info.ID, "content": "Updated through REST with the same answer scopes.", "edit_summary": "REST edit",
	}, http.StatusOK, nil)
	callMCPFixture(t, answers, "update_answer", map[string]any{
		"id": answerID, "content": "Updated through MCP with the same answer scopes.", "edit_summary": "MCP edit",
	}, 0)
	api.request(t, http.MethodGet, "/answer/api/v1/question/info?id="+questionID, answerBearer, nil, http.StatusForbidden, nil)
	callMCPFixture(t, answers, "get_questions", map[string]any{}, http.StatusForbidden)
	callMCPFixture(t, answers, "get_question_detail", map[string]any{"question_id": questionID}, http.StatusForbidden)
	readBearer, readOnly := tokenClient(memberSession, []string{pat.ScopeQuestionRead},
		[]string{"get_question_detail", "get_questions", "get_tags", "get_tag_detail"}, true)
	api.request(t, http.MethodPost, "/answer/api/v1/question", readBearer, questionBody, http.StatusForbidden, nil)
	callMCPFixture(t, readOnly, "ask_question", map[string]any{
		"title": questionBody["title"], "content": questionBody["content"], "tags": []string{"pat-fixture"},
	}, http.StatusForbidden)
	userBearer, users := tokenClient(memberSession, []string{pat.ScopeUserRead}, []string{"get_user"}, false)
	api.request(t, http.MethodGet, "/answer/api/v1/personal/user/info?username=pat-member", userBearer, nil, http.StatusOK, nil)
	require.Contains(t, readTool(users, "get_user", map[string]any{"username": "pat-member"}), "pat-member")
	// Disabling writes applies to both open transports without affecting REST writes.
	api.request(t, http.MethodPut, "/answer/admin/api/mcp-config", adminSession, schema.SiteMCPReq{Enabled: true}, http.StatusOK, nil)
	assertToolNames(questions, questionReadTools)
	assertToolNames(answers, []string{"get_answers_by_question_id"})
	callMCPFixture(t, questions, "ask_question", nil, http.StatusForbidden)
	callMCPFixture(t, answers, "post_answer", nil, http.StatusForbidden)
	api.request(t, http.MethodPut, "/answer/api/v1/answer", answerBearer, map[string]string{
		"id": restAnswer.Info.ID, "content": "REST still allows this edit while MCP writes are disabled.", "edit_summary": "REST write remains enabled",
	}, http.StatusOK, nil)
	// The transport toggle does not change the token's REST permissions.
	api.request(t, http.MethodPut, "/answer/admin/api/mcp-config", adminSession, schema.SiteMCPReq{Enabled: false}, http.StatusOK, nil)
	api.request(t, http.MethodGet, "/answer/api/v1/question/info?id="+questionID, questionBearer, nil, http.StatusOK, nil)
	_, err = questions.ListTools(t.Context(), mcp.ListToolsRequest{})
	require.Error(t, err)
	_, err = users.ListTools(t.Context(), mcp.ListToolsRequest{})
	require.Error(t, err)
	api.request(t, http.MethodPut, "/answer/admin/api/mcp-config", adminSession, schema.SiteMCPReq{Enabled: true}, http.StatusOK, nil)
	require.Contains(t, readTool(questions, "get_questions", map[string]any{}), questionID)
	require.Contains(t, readTool(users, "get_user", map[string]any{"username": "pat-member"}), "pat-member")
}
