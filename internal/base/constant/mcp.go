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

package constant

import "slices"

const (
	MCPServerName    = "Apache Answer MCP Server"
	MCPServerVersion = "1.0.0"

	MCPPath        = "/answer/api/v1/mcp"
	MCPSSEPath     = "/answer/api/v1/mcp/sse"
	MCPMessagePath = "/answer/api/v1/mcp/message"
)

// MCPReadTools identifies tools that legacy instance API keys may call.
var MCPReadTools = []string{
	"get_questions", "get_question_detail", "get_answers_by_question_id", "get_comments", "get_tags",
	"get_tag_detail", "get_user", "semantic_search", "get_reactions",
}

var MCPWriteTools = []string{
	"add_comment", "vote_up", "vote_down", "add_or_remove_reaction",
	"ask_question", "post_answer", "update_question", "update_answer", "accept_answer",
}

func MCPToolKind(name string) (write, known bool) {
	if slices.Contains(MCPWriteTools, name) {
		return true, true
	}
	return false, slices.Contains(MCPReadTools, name)
}
