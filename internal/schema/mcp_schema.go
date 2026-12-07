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

package schema

import (
	"strings"

	"github.com/apache/answer/pkg/converter"
	"github.com/mark3labs/mcp-go/mcp"
)

const (
	// MCPDefaultPage is the default page number for MCP list tools.
	MCPDefaultPage = 1
	// MCPDefaultPageSize is the default number of results per page for MCP list tools.
	MCPDefaultPageSize = 5
	// MCPMaxPageSize is the upper bound for page_size so clients cannot request unbounded results.
	MCPMaxPageSize = 50
	// MCPDefaultTopK is the default number of semantic search results.
	MCPDefaultTopK = 5
	// MCPMaxTopK is the upper bound for top_k so a client cannot request an
	// unbounded dump of everything stored in the vectors.
	MCPMaxTopK = 50

	MCPSearchCondKeyword       = "keyword"
	MCPSearchCondUsername      = "username"
	MCPSearchCondScore         = "score"
	MCPSearchCondTag           = "tag"
	MCPSearchCondPage          = "page"
	MCPSearchCondPageSize      = "page_size"
	MCPSearchCondTagName       = "tag_name"
	MCPSearchCondQuestionID    = "question_id"
	MCPSearchCondObjectID      = "object_id"
	MCPSearchCondSemanticQuery = "query"
	MCPSearchCondTopK          = "top_k"
)

type MCPSearchCond struct {
	Keyword    string   `json:"keyword"`
	Username   string   `json:"username"`
	Score      int      `json:"score"`
	Tags       []string `json:"tags"`
	QuestionID string   `json:"question_id"`
	Page       int      `json:"page"`
	PageSize   int      `json:"page_size"`
}

type MCPSearchQuestionDetail struct {
	QuestionID string `json:"question_id"`
}

type MCPSearchCommentCond struct {
	ObjectID string `json:"object_id"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
}

type MCPSearchTagCond struct {
	TagName string `json:"tag_name"`
}

type MCPSearchUserCond struct {
	Username string `json:"username"`
}

type MCPSearchQuestionInfoResp struct {
	QuestionID string `json:"question_id"`
	Title      string `json:"title"`
	Content    string `json:"content"`
	Link       string `json:"link"`
}

type MCPSearchAnswerInfoResp struct {
	QuestionID    string `json:"question_id"`
	QuestionTitle string `json:"question_title,omitempty"`
	AnswerID      string `json:"answer_id"`
	AnswerContent string `json:"answer_content"`
	Link          string `json:"link"`
}

type MCPSearchTagResp struct {
	TagName     string `json:"tag_name"`
	DisplayName string `json:"display_name"`
	Description string `json:"description"`
	Link        string `json:"link"`
}

type MCPSearchUserInfoResp struct {
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Avatar      string `json:"avatar"`
	Link        string `json:"link"`
}

type MCPSearchCommentInfoResp struct {
	CommentID string `json:"comment_id"`
	Content   string `json:"content"`
	ObjectID  string `json:"object_id"`
	Link      string `json:"link"`
}

// MCPSemanticSearchCond is the condition for semantic search.
type MCPSemanticSearchCond struct {
	Query string `json:"query"`
	TopK  int    `json:"top_k"`
}

// MCPSemanticSearchResp is a single semantic search result.
type MCPSemanticSearchResp struct {
	ObjectID   string                      `json:"object_id"`
	ObjectType string                      `json:"object_type"`
	Title      string                      `json:"title"`
	Content    string                      `json:"content"`
	Score      float64                     `json:"score"`
	Link       string                      `json:"link"`
	Answers    []*MCPSemanticSearchAnswer  `json:"answers,omitempty"`
	Comments   []*MCPSemanticSearchComment `json:"comments,omitempty"`
}

// MCPSemanticSearchAnswer is an answer in a semantic search result.
type MCPSemanticSearchAnswer struct {
	AnswerID string                      `json:"answer_id"`
	Content  string                      `json:"content"`
	Comments []*MCPSemanticSearchComment `json:"comments,omitempty"`
}

// MCPSemanticSearchComment is a comment in a semantic search result.
type MCPSemanticSearchComment struct {
	CommentID string `json:"comment_id"`
	Content   string `json:"content"`
}

func NewMCPSemanticSearchCond(request mcp.CallToolRequest) *MCPSemanticSearchCond {
	cond := &MCPSemanticSearchCond{TopK: MCPDefaultTopK}
	if query, ok := getRequestValue(request, MCPSearchCondSemanticQuery); ok {
		cond.Query = query
	}
	// GetInt accepts the number and string forms of the argument, matching the
	// way the pagination arguments are read.
	if topK := request.GetInt(MCPSearchCondTopK, MCPDefaultTopK); topK > 0 {
		if topK > MCPMaxTopK {
			// Cap the requested result count like page_size, so a client cannot
			// ask for an unbounded dump of everything stored in the vectors.
			topK = MCPMaxTopK
		}
		cond.TopK = topK
	}
	return cond
}

func NewMCPSearchCond(request mcp.CallToolRequest) *MCPSearchCond {
	cond := &MCPSearchCond{}
	if keyword, ok := getRequestValue(request, MCPSearchCondKeyword); ok {
		cond.Keyword = keyword
	}
	if username, ok := getRequestValue(request, MCPSearchCondUsername); ok {
		cond.Username = username
	}
	// The get_questions tool declares score as a string argument, so read it the
	// same way the pagination arguments are read: both the string and the number
	// form are accepted instead of silently ignoring one of them.
	cond.Score = request.GetInt(MCPSearchCondScore, 0)
	if tag, ok := getRequestValue(request, MCPSearchCondTag); ok {
		cond.Tags = splitTagList(tag)
	}
	if questionID, ok := getRequestValue(request, MCPSearchCondQuestionID); ok {
		cond.QuestionID = questionID
	}
	cond.Page, cond.PageSize = newMCPPagination(request)
	return cond
}

func NewMCPSearchAnswerCond(request mcp.CallToolRequest) *MCPSearchCond {
	cond := &MCPSearchCond{}
	if questionID, ok := getRequestValue(request, MCPSearchCondQuestionID); ok {
		cond.QuestionID = questionID
	}
	return cond
}

func NewMCPSearchQuestionDetail(request mcp.CallToolRequest) *MCPSearchQuestionDetail {
	cond := &MCPSearchQuestionDetail{}
	if questionID, ok := getRequestValue(request, MCPSearchCondQuestionID); ok {
		cond.QuestionID = questionID
	}
	return cond
}

func NewMCPSearchCommentCond(request mcp.CallToolRequest) *MCPSearchCommentCond {
	cond := &MCPSearchCommentCond{}
	if keyword, ok := getRequestValue(request, MCPSearchCondObjectID); ok {
		cond.ObjectID = keyword
	}
	cond.Page, cond.PageSize = newMCPPagination(request)
	return cond
}

// newMCPPagination reads the page and page_size arguments, applying defaults
// and an upper bound on page_size.
func newMCPPagination(request mcp.CallToolRequest) (page, pageSize int) {
	page = request.GetInt(MCPSearchCondPage, MCPDefaultPage)
	if page < 1 {
		page = MCPDefaultPage
	}
	pageSize = request.GetInt(MCPSearchCondPageSize, MCPDefaultPageSize)
	if pageSize < 1 {
		pageSize = MCPDefaultPageSize
	}
	if pageSize > MCPMaxPageSize {
		pageSize = MCPMaxPageSize
	}
	return page, pageSize
}

func NewMCPSearchTagCond(request mcp.CallToolRequest) *MCPSearchTagCond {
	cond := &MCPSearchTagCond{}
	if tagName, ok := getRequestValue(request, MCPSearchCondTagName); ok {
		cond.TagName = tagName
	}
	return cond
}

func NewMCPSearchUserCond(request mcp.CallToolRequest) *MCPSearchUserCond {
	cond := &MCPSearchUserCond{}
	if username, ok := getRequestValue(request, MCPSearchCondUsername); ok {
		cond.Username = username
	}
	return cond
}

// splitTagList splits a tag filter on the separators the get_questions tool
// documents (semicolon separated) and the comma form earlier clients used,
// trimming surrounding whitespace and dropping empty entries.
func splitTagList(tag string) []string {
	fields := strings.FieldsFunc(tag, func(r rune) bool { return r == ',' || r == ';' })
	tags := make([]string, 0, len(fields))
	for _, field := range fields {
		if trimmed := strings.TrimSpace(field); trimmed != "" {
			tags = append(tags, trimmed)
		}
	}
	return tags
}

func getRequestValue(request mcp.CallToolRequest, key string) (string, bool) {
	value, ok := request.GetArguments()[key].(string)
	if !ok {
		return "", false
	}
	return value, true
}

func (cond *MCPSearchCond) ToQueryString() string {
	var queryBuilder strings.Builder
	if len(cond.Keyword) > 0 {
		queryBuilder.WriteString(cond.Keyword)
	}
	if len(cond.Username) > 0 {
		queryBuilder.WriteString(" user:" + cond.Username)
	}
	if cond.Score > 0 {
		queryBuilder.WriteString(" score:" + converter.IntToString(int64(cond.Score)))
	}
	if len(cond.Tags) > 0 {
		for _, tag := range cond.Tags {
			queryBuilder.WriteString(" [" + tag + "]")
		}
	}
	return strings.TrimSpace(queryBuilder.String())
}
