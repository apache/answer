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
	"net/http"
	"net/url"
	"strings"
	"unicode"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/base/middleware"
	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/internal/service/role"
	"github.com/apache/answer/pkg/display"
	"github.com/apache/answer/pkg/uid"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

type mcpParticipationArgs struct {
	ID             string   `json:"id"`
	ObjectID       string   `json:"object_id"`
	ObjectType     string   `json:"object_type"`
	QuestionID     string   `json:"question_id"`
	AnswerID       string   `json:"answer_id"`
	ReplyID        string   `json:"reply_to_comment_id"`
	Title          *string  `json:"title"`
	Content        *string  `json:"content"`
	Tags           []string `json:"tags"`
	Emoji          string   `json:"emoji"`
	Action         string   `json:"action"`
	EditSummary    string   `json:"edit_summary"`
	DryRun         bool     `json:"dry_run"`
	AllowDuplicate bool     `json:"allow_duplicate"`
	IsCancel       bool     `json:"is_cancel"`
}

func mcpText(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (g *MCPGateway) parseParticipation(request mcp.CallToolRequest) (*mcpParticipationArgs, error) {
	definition, exists := g.definitions[request.Params.Name]
	if !exists {
		return nil, fmt.Errorf("unknown MCP participation tool")
	}
	encoded, err := json.Marshal(request.Params.Arguments)
	if err != nil {
		return nil, err
	}
	var values map[string]any
	if err := json.Unmarshal(encoded, &values); err != nil {
		return nil, fmt.Errorf("tool arguments must be an object")
	}
	for key := range values {
		if _, known := definition.InputSchema.Properties[key]; !known {
			return nil, fmt.Errorf("unsupported argument: %s", key)
		}
	}
	for _, key := range definition.InputSchema.Required {
		value, present := values[key]
		if !present || value == nil {
			return nil, fmt.Errorf("missing argument: %s", key)
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) == "" {
			return nil, fmt.Errorf("empty argument: %s", key)
		}
	}
	var args mcpParticipationArgs
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&args); err != nil {
		return nil, fmt.Errorf("invalid tool argument types: %s", err)
	}
	if args.ObjectType != "" && args.ObjectType != constant.QuestionObjectType && args.ObjectType != constant.AnswerObjectType {
		return nil, fmt.Errorf("object_type must be question or answer")
	}
	return &args, nil
}

func (g *MCPGateway) ParticipationHandler() server.ToolHandlerFunc {
	return func(ctx context.Context, request mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		args, err := g.parseParticipation(request)
		if err != nil {
			return mcpFailure(http.StatusBadRequest, "base.request_format_error", err.Error(), nil), nil
		}
		access, ok := ctx.Value(mcpAccessKey{}).(*middleware.MCPAccess)
		if !ok {
			return mcpFailure(http.StatusUnauthorized, reason.UnauthorizedError, "Missing MCP tool authorization", nil), nil
		}
		userID := ""
		admin := false
		if access.User != nil {
			userID = access.User.UserID
			admin = access.User.RoleID == role.RoleAdminID || access.User.RoleID == role.RoleModeratorID
		}
		site, err := g.controller.siteInfoService.GetSiteGeneral(ctx)
		if err != nil {
			return mcpAccessFailure(err), nil
		}
		seo, err := g.controller.siteInfoService.GetSiteSeo(ctx)
		if err != nil {
			return mcpAccessFailure(err), nil
		}
		baseURL := strings.TrimRight(site.SiteUrl, "/")
		name := request.Params.Name
		method, path := http.MethodPost, ""
		var body any
		var target *mcpObject
		if args.ObjectID != "" || args.ID != "" {
			objectID := args.ObjectID
			if objectID == "" {
				objectID = args.ID
			}
			target, err = g.controller.resolveMCPObject(ctx, objectID, userID, admin)
			if err != nil {
				return mcpAccessFailure(err), nil
			}
			if args.ObjectType != "" && args.ObjectType != target.kind {
				return mcpFailure(http.StatusBadRequest, "base.request_format_error", "object_type does not match object_id", nil), nil
			}
		}
		switch name {
		case "ask_question":
			path = "/question"
			tags := make([]schema.TagItem, 0, len(args.Tags))
			for _, slug := range args.Tags {
				tags = append(tags, schema.TagItem{SlugName: slug, DisplayName: slug})
			}
			body = map[string]any{"title": mcpText(args.Title), "content": mcpText(args.Content), "tags": tags}
		case "post_answer":
			path = "/answer"
			body = map[string]string{"question_id": args.QuestionID, "content": mcpText(args.Content)}
		case "add_comment":
			path = "/comment"
			replyID := args.ReplyID
			if replyID != "" {
				replyID = uid.DeShortID(replyID)
				reply, exists, err := g.controller.commentRepo.GetComment(ctx, replyID)
				if err != nil {
					return mcpAccessFailure(err), nil
				}
				if !exists || uid.DeShortID(reply.ObjectID) != target.id {
					return mcpFailure(http.StatusBadRequest, reason.CommentNotFound, "Reply comment must belong to the same object", nil), nil
				}
			}
			body = map[string]string{"object_id": target.id, "original_text": mcpText(args.Content), "reply_comment_id": replyID}
		case "vote_up", "vote_down":
			path = "/vote/" + strings.TrimPrefix(name, "vote_")
			body = map[string]any{"object_id": target.id, "is_cancel": args.IsCancel}
		case "get_reactions":
			method, path = http.MethodGet, "/meta/reaction?"+url.Values{"object_id": {target.id}}.Encode()
		case "add_or_remove_reaction":
			method, path = http.MethodPut, "/meta/reaction"
			body = map[string]string{"object_id": target.id, "emoji": args.Emoji, "reaction": args.Action}
		case "update_question":
			if target.kind != constant.QuestionObjectType || target.owner != userID {
				return mcpFailure(http.StatusForbidden, "base.forbidden_error", "MCP edits are limited to the caller's own questions", nil), nil
			}
			if args.Title == nil && args.Content == nil {
				return mcpFailure(http.StatusBadRequest, "base.request_format_error", "Provide title or content", nil), nil
			}
			title, content := target.title, target.content
			if args.Title != nil {
				title = *args.Title
			}
			if args.Content != nil {
				content = *args.Content
			}
			method, path = http.MethodPut, "/question"
			body = map[string]any{"id": target.id, "title": title, "content": content, "tags": target.tags, "edit_summary": args.EditSummary}
		case "update_answer":
			if target.kind != constant.AnswerObjectType || target.owner != userID {
				return mcpFailure(http.StatusForbidden, "base.forbidden_error", "MCP edits are limited to the caller's own answers", nil), nil
			}
			if args.Content == nil {
				return mcpFailure(http.StatusBadRequest, "base.request_format_error", "Provide content", nil), nil
			}
			method, path = http.MethodPut, "/answer"
			body = map[string]string{"id": target.id, "content": *args.Content, "edit_summary": args.EditSummary}
		case "accept_answer":
			question, err := g.controller.resolveMCPObject(ctx, args.QuestionID, userID, admin)
			if err != nil {
				return mcpAccessFailure(err), nil
			}
			if question.kind != constant.QuestionObjectType || question.owner != userID {
				return mcpFailure(http.StatusForbidden, "base.forbidden_error", "Only the question author can accept an answer", nil), nil
			}
			answer, err := g.controller.resolveMCPObject(ctx, args.AnswerID, userID, admin)
			if err != nil {
				return mcpAccessFailure(err), nil
			}
			if answer.kind != constant.AnswerObjectType || uid.DeShortID(answer.questionID) != question.id {
				return mcpFailure(http.StatusBadRequest, reason.AnswerNotFound, "The answer must belong to the question", nil), nil
			}
			args.AnswerID = answer.id
			target = question
			path = "/answer/acceptance"
			body = map[string]string{"question_id": question.id, "answer_id": args.AnswerID}
		default:
			return mcpFailure(http.StatusForbidden, "base.forbidden_error", "Unsupported MCP operation", nil), nil
		}
		if name == "ask_question" || name == "post_answer" {
			preview, err := g.actions.execute(ctx, method, "/answer/api/v1"+path, body, true)
			if err != nil {
				return mcpAccessFailure(err), nil
			}
			if preview.Code != http.StatusOK {
				return mcpActionFailure(preview), nil
			}
			var assessment schema.ContentPreview
			if err := json.Unmarshal(preview.Data, &assessment); err != nil {
				return mcpAccessFailure(err), nil
			}
			duplicates := []map[string]string{}
			if name == "ask_question" {
				duplicates, err = g.likelyDuplicates(ctx, mcpText(args.Title), baseURL, seo.Permalink)
				if err != nil {
					return mcpAccessFailure(err), nil
				}
			}
			if args.DryRun {
				return mcpStructured(map[string]any{"dry_run": true, "valid": assessment.Valid,
					"would_create_tags": assessment.WouldCreateTags, "requires_captcha": assessment.RequiresCaptcha,
					"moderation": assessment.Moderation, "duplicates": duplicates, "moderation_status": "preview"}), nil
			}
			if !assessment.Valid {
				return mcpFailure(http.StatusBadRequest, "error.object.captcha_verification_failed", "Complete the CAPTCHA through the web interface", nil), nil
			}
			if len(duplicates) > 0 && !args.AllowDuplicate {
				return mcpStructured(map[string]any{"created": false, "id": duplicates[0]["id"], "url": duplicates[0]["url"],
					"moderation_status": "duplicate_found", "duplicates": duplicates}), nil
			}
		}
		response, err := g.actions.execute(ctx, method, "/answer/api/v1"+path, body, false)
		if err != nil {
			return mcpAccessFailure(err), nil
		}
		if response.Code != http.StatusOK {
			return mcpActionFailure(response), nil
		}
		var data any
		if err := json.Unmarshal(response.Data, &data); err != nil {
			return mcpAccessFailure(err), nil
		}
		if name == "get_reactions" {
			summary := any([]any{})
			if values, ok := data.(map[string]any); ok && values["reaction_summary"] != nil {
				summary = values["reaction_summary"]
			}
			return mcpStructured(map[string]any{"available_emojis": []string{"heart", "smile", "frown"}, "reaction_summary": summary}), nil
		}
		id, questionID, title, answerID := "", args.QuestionID, "", ""
		if target != nil {
			id, questionID, title = target.id, target.questionID, target.title
			if target.kind == constant.AnswerObjectType {
				answerID = target.id
			}
		}
		values, _ := data.(map[string]any)
		info := values
		if nested, ok := values["info"].(map[string]any); ok {
			info = nested
		}
		if value, ok := info["id"].(string); ok {
			id = value
		}
		switch name {
		case "ask_question":
			questionID, title = id, mcpText(args.Title)
		case "post_answer":
			answerID = id
			if question, ok := values["question"].(map[string]any); ok {
				title, _ = question["title"].(string)
			}
		case "accept_answer":
			id, answerID = args.AnswerID, args.AnswerID
		case "update_question":
			if args.Title != nil {
				title = *args.Title
			}
		}
		link := display.QuestionURL(seo.Permalink, baseURL, questionID, title)
		if name == "add_comment" {
			id, _ = info["comment_id"].(string)
			link = display.CommentURL(seo.Permalink, baseURL, questionID, title, answerID, id)
		} else if answerID != "" {
			link = display.AnswerURL(seo.Permalink, baseURL, questionID, title, answerID)
		}
		status := "applied"
		if name == "ask_question" || name == "post_answer" || name == "add_comment" || name == "update_question" || name == "update_answer" {
			status = mcpModerationStatus(info)
		}
		return mcpStructured(map[string]any{"id": id, "url": link, "moderation_status": status, "data": data}), nil
	}
}

func mcpActionFailure(response *mcpActionResponse) *mcp.CallToolResult {
	var data any
	_ = json.Unmarshal(response.Data, &data)
	return mcpFailure(response.Code, response.Reason, response.Message, data)
}

func mcpModerationStatus(info map[string]any) string {
	if waiting, exists := info["wait_for_review"].(bool); exists {
		if waiting {
			return "pending"
		}
		return "published"
	}
	switch fmt.Sprint(info["status"]) {
	case "1", "available", "published", "2", "closed":
		return "published"
	case "11", "pending":
		return "pending"
	case "10", "deleted":
		return "rejected"
	default:
		return "applied"
	}
}

func titleWords(title string) map[string]bool {
	result := make(map[string]bool)
	for _, word := range strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		result[word] = true
	}
	return result
}

func likelySameTitle(left, right string) bool {
	a, b := titleWords(left), titleWords(right)
	intersection := 0
	for word := range a {
		if b[word] {
			intersection++
		}
	}
	union := len(a) + len(b) - intersection
	return union > 0 && float64(intersection)/float64(union) >= .8
}

func (g *MCPGateway) likelyDuplicates(ctx context.Context, title, baseURL string, permalink int) ([]map[string]string, error) {
	response, err := g.actions.execute(ctx, http.MethodGet, "/answer/api/v1/question/similar?"+url.Values{"title": {title}}.Encode(), nil, false)
	if err != nil {
		return nil, err
	}
	if response.Code != http.StatusOK {
		return nil, fmt.Errorf("similarity check failed with HTTP %d", response.Code)
	}
	var questions []schema.QuestionBaseInfo
	if err := json.Unmarshal(response.Data, &questions); err != nil {
		return nil, err
	}
	result := []map[string]string{}
	for _, question := range questions {
		if likelySameTitle(title, question.Title) {
			result = append(result, map[string]string{"id": question.ID, "title": question.Title,
				"url": display.QuestionURL(permalink, baseURL, question.ID, question.Title)})
		}
	}
	return result, nil
}
