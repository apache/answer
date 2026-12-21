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

package server

import (
	"bytes"
	"html/template"
	"testing"

	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/ui"
	"github.com/segmentfault/pacman/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/net/html"
)

// TestQuestionTemplateRendersQuestionListAvatar verifies that the question
// list template renders the operator avatar as the URL supplied by the
// backend (already a full URL or empty), without an extra "/users/" prefix,
// and with a decorative empty alt attribute.
func TestQuestionTemplateRendersQuestionListAvatar(t *testing.T) {
	templateContent, err := ui.Template.ReadFile("template/question.html")
	require.NoError(t, err)

	fm := template.FuncMap{}
	for name, fn := range funcMap {
		fm[name] = fn
	}
	fm["translator"] = func(la i18n.Language, data string, params ...any) string {
		return data
	}
	fm["translatorTimeFormatLongDate"] = func(la i18n.Language, tz string, timestamp int64) string {
		return "January 2, 2006"
	}
	fm["translatorTimeFormat"] = func(la i18n.Language, tz string, timestamp int64) string {
		return "just now"
	}

	const stubTemplates = `{{define "header"}}{{end}}{{define "footer"}}{{end}}{{define "sort-btns"}}{{end}}{{define "page"}}{{end}}{{define "hot-question"}}{{end}}`

	tpl, err := template.New("question.html").Funcs(fm).Parse(string(templateContent))
	require.NoError(t, err)
	_, err = tpl.Parse(stubTemplates)
	require.NoError(t, err)

	tests := []struct {
		name    string
		baseURL string
		avatar  string
	}{
		{
			name:    "custom upload avatar without subpath",
			baseURL: "",
			avatar:  "https://meta.answer.dev/uploads/avatar/4HUKzx2LzCC.jpg",
		},
		{
			name:    "gravatar avatar with subpath site",
			baseURL: "/answer",
			avatar:  "https://www.gravatar.com/avatar/f296bdfb?d=identicon",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := map[string]any{
				"baseURL":  tt.baseURL,
				"language": i18n.Language("en-US"),
				"timezone": "UTC",
				"useTitle": false,
				"data": []*schema.QuestionPageResp{
					{
						ID:          "1",
						Title:       "How do I render an avatar?",
						Description: "Avatar rendering question",
						OperatedAt:  1700000000,
						Operator: &schema.QuestionPageRespOperator{
							Username:    "alice",
							DisplayName: "Alice",
							Rank:        10,
							Avatar:      tt.avatar,
						},
					},
				},
			}

			var buf bytes.Buffer
			require.NoError(t, tpl.Execute(&buf, data))

			doc, err := html.Parse(&buf)
			require.NoError(t, err)

			var images []*html.Node
			var collect func(*html.Node)
			collect = func(n *html.Node) {
				if n.Type == html.ElementNode && n.Data == "img" {
					images = append(images, n)
				}
				for child := n.FirstChild; child != nil; child = child.NextSibling {
					collect(child)
				}
			}
			collect(doc)

			require.Len(t, images, 1)
			attrs := map[string]string{}
			for _, attr := range images[0].Attr {
				attrs[attr.Key] = attr.Val
			}

			assert.Equal(t, tt.avatar, attrs["src"])
			assert.NotContains(t, attrs["src"], "/users/")
			alt, hasAlt := attrs["alt"]
			assert.True(t, hasAlt, "img must have an alt attribute")
			assert.Equal(t, "", alt)
		})
	}
}
