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

package mcp_tools

import "github.com/mark3labs/mcp-go/mcp"

func ParticipationTools() []mcp.Tool {
	object := func() mcp.ToolOption {
		return mcp.WithString("object_id", mcp.Required(), mcp.Description("Question or answer ID"))
	}
	kind := func() mcp.ToolOption {
		return mcp.WithString("object_type", mcp.Required(), mcp.Enum("question", "answer"))
	}
	text := func(name string) mcp.ToolOption { return mcp.WithString(name, mcp.Required()) }
	preview := func() mcp.ToolOption {
		return mcp.WithBoolean("dry_run", mcp.Description("Validate without creating content, tags, activity, or notifications; reports unsupported reviewer previews as unknown"))
	}
	tool := func(name, description string, write bool, properties ...mcp.ToolOption) mcp.Tool {
		options := []mcp.ToolOption{mcp.WithDescription(description), mcp.WithReadOnlyHintAnnotation(!write), mcp.WithDestructiveHintAnnotation(write), mcp.WithIdempotentHintAnnotation(!write)}
		return mcp.NewTool(name, append(options, properties...)...)
	}
	return []mcp.Tool{
		tool("add_comment", "Add a comment as the PAT owner, subject to existing visibility, permissions, rate limits and review.", true,
			object(), text("content"), mcp.WithString("reply_to_comment_id")),
		tool("vote_up", "Upvote a question or answer as the PAT owner. Existing reputation, ownership and rate limits apply.", true,
			object(), kind(), mcp.WithBoolean("is_cancel", mcp.Description("Retract an existing upvote"))),
		tool("vote_down", "Downvote a question or answer as the PAT owner. Existing reputation, ownership and rate limits apply.", true,
			object(), kind(), mcp.WithBoolean("is_cancel", mcp.Description("Retract an existing downvote"))),
		tool("get_reactions", "List available reaction identifiers and the current reaction summary for a visible question or answer.", false, object()),
		tool("add_or_remove_reaction", "Activate or deactivate a reaction as the PAT owner. Inspect get_reactions first.", true,
			object(), kind(), mcp.WithString("emoji", mcp.Required(), mcp.Enum("heart", "smile", "frown")),
			mcp.WithString("action", mcp.Required(), mcp.Enum("activate", "deactivate"))),
		tool("ask_question", "Create a question as the PAT owner. Search get_questions first when read scopes are available. The handler also checks likely duplicates and returns an existing link before publication; allow_duplicate explicitly proceeds. Use dry_run for side-effect-free validation.", true,
			text("title"), text("content"), mcp.WithArray("tags", mcp.Required(), mcp.WithStringItems()), preview(),
			mcp.WithBoolean("allow_duplicate", mcp.Description("Explicitly proceed despite a likely duplicate"))),
		tool("post_answer", "Post an answer as the PAT owner, preserving existing permissions, answer limits, CAPTCHA and moderation. Use dry_run to preview validation.", true,
			text("question_id"), text("content"), preview()),
		tool("update_question", "Edit only the PAT owner's own question. Omitted title/content are preserved; normal version history and review apply.", true,
			text("id"), mcp.WithString("title"), mcp.WithString("content"), mcp.WithString("edit_summary")),
		tool("update_answer", "Edit only the PAT owner's own answer. Normal version history and review apply.", true,
			text("id"), mcp.WithString("content"), mcp.WithString("edit_summary")),
		tool("accept_answer", "Accept an answer only as the question's author, preserving existing acceptance and self-answer restrictions.", true,
			text("question_id"), text("answer_id")),
	}
}
