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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReplaceSearchContent(t *testing.T) {
	content := "user:aaa [tag] ssssfdfdf-as#fsadf"
	replacedContent, patterns := ReplaceSearchContent(content)
	ret := strings.Join(append(patterns, replacedContent), " ")

	assert.Equal(t, "user:aaa [tag] ssssfdfdf as fsadf", ret)

	content = "user:aaa-sss [tag1] ssssfdfdf-as#fsadf [tag2] score:3"
	replacedContent, patterns = ReplaceSearchContent(content)
	ret = strings.Join(append(patterns, replacedContent), " ")

	assert.Equal(t, "user:aaa-sss score:3 [tag1] [tag2] ssssfdfdf as fsadf", ret)
}

func TestReplaceSearchContentTags(t *testing.T) {
	tests := []struct {
		name         string
		query        string
		wantContent  string
		wantPatterns []string
	}{
		{name: "plain", query: "[cts]", wantPatterns: []string{"[cts]"}},
		{name: "hyphen", query: "[react-native]", wantPatterns: []string{"[react-native]"}},
		{name: "plus", query: "[c++] foo", wantContent: "foo", wantPatterns: []string{"[c++]"}},
		{name: "hash", query: "[c#]", wantPatterns: []string{"[c#]"}},
		{name: "dot", query: "[node.js]", wantPatterns: []string{"[node.js]"}},
		{name: "underscore", query: "[my_tag]", wantPatterns: []string{"[my_tag]"}},
		{name: "other special chars", query: "[a(b)<c>*]", wantPatterns: []string{"[a(b)<c>*]"}},
		{name: "non-ASCII", query: "[日本語]", wantPatterns: []string{"[日本語]"}},
		{name: "uppercase kept for parser", query: "[C#]", wantPatterns: []string{"[C#]"}},
		{name: "space", query: "[foo bar]", wantPatterns: []string{"[foo bar]"}},
		{
			name:         "score filter inside tag",
			query:        "[score:3] database",
			wantContent:  "database",
			wantPatterns: []string{"[score:3]"},
		},
		{
			name:         "user filter inside tag",
			query:        "[user:me] database",
			wantContent:  "database",
			wantPatterns: []string{"[user:me]"},
		},
		{
			name:         "filter inside tag and outside",
			query:        "[score:3] score:5 database",
			wantContent:  "database",
			wantPatterns: []string{"score:5", "[score:3]"},
		},
		{
			name:         "multiple tags are not merged",
			query:        "[a] foo [b-c]",
			wantContent:  "foo",
			wantPatterns: []string{"[a]", "[b-c]"},
		},
		{
			name:         "mixed with key:value and words",
			query:        "user:x [c++] foo-bar [react-native] score:3",
			wantContent:  "foo bar",
			wantPatterns: []string{"user:x", "score:3", "[c++]", "[react-native]"},
		},
		{name: "empty brackets are not a tag", query: "[] foo", wantContent: "[] foo"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			content, patterns := ReplaceSearchContent(tt.query)
			assert.Equal(t, tt.wantContent, content)
			assert.Equal(t, tt.wantPatterns, patterns)
		})
	}
}

func TestSearchDTOCheckKeepsTag(t *testing.T) {
	dto := &SearchDTO{Query: "[react-native] how-to"}
	_, err := dto.Check()
	require.NoError(t, err)
	assert.Equal(t, "[react-native] how to", dto.Query)
}
