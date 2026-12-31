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
	"html/template"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	templaterender "github.com/apache/answer/internal/controller/template_render"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/pkg/converter"
	"github.com/apache/answer/pkg/htmltext"
	"github.com/apache/answer/ui"
	"github.com/gin-gonic/gin"
	"github.com/segmentfault/pacman/i18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// GetStyle scrapes the script and stylesheet paths out of the built
// index.html and every server-rendered page reuses them. The scrape is
// coupled to the exact attribute order and attribute set that the frontend
// build tool writes into those tags, and nothing in the system reports a
// mismatch: the frontend build still succeeds, the dev server still works,
// the binary still compiles, and the server-rendered pages simply come back
// with no script tags and no stylesheet.
//
// Assert the coupling directly so a change to the emitted tag shape fails
// here instead of shipping.
func TestGetStyleResolvesBuiltAssets(t *testing.T) {
	const builtIndexPath = "build/index.html"

	raw, err := ui.Build.ReadFile(builtIndexPath)
	if err != nil {
		t.Skipf("no frontend build embedded at %s; build the frontend and re-run: %v", builtIndexPath, err)
	}

	scripts, css := GetStyle()

	require.NotEmpty(t, scripts,
		"no script sources parsed out of %s; server-rendered pages would load without any JavaScript", builtIndexPath)
	for i, src := range scripts {
		require.NotEmpty(t, src, "script source %d parsed out of %s is empty", i, builtIndexPath)
	}

	require.NotEmpty(t, css,
		"no stylesheet href parsed out of %s; server-rendered pages would load unstyled", builtIndexPath)
	for i, href := range css {
		require.NotEmpty(t, href,
			"stylesheet href %d parsed out of %s is empty; server-rendered pages would load unstyled", i, builtIndexPath)
	}

	// Finding every stylesheet matters as much as finding one. The build emits
	// more than a single entry stylesheet, and a parser that stopped at the
	// first one would still satisfy every assertion above while half the page's
	// CSS silently stopped loading. That regression has happened once already.
	//
	// Count them again by a deliberately different and cruder method than the
	// parser uses, so the two have to agree. It is a lower bound: a build that
	// quotes attributes differently drives this to zero and the comparison
	// simply stops constraining, which is why it supplements the assertions
	// above rather than replacing them.
	declared := strings.Count(string(raw), `rel="stylesheet"`)
	require.GreaterOrEqual(t, len(css), declared,
		"%s declares at least %d stylesheets but only %d were parsed out of it; "+
			"server-rendered pages would load missing part of their CSS",
		builtIndexPath, declared, len(css))
}

func TestFetchPlainExcerpt(t *testing.T) {
	t.Run("empty input", func(t *testing.T) {
		assert.Empty(t, fetchPlainExcerpt("", 240))
	})

	t.Run("decodes html entities and strips tags", func(t *testing.T) {
		rendered := converter.Markdown2HTML("I've been in China for a month and it doesn't work & \"quotes\" `<script>alert(1)</script>`")
		got := fetchPlainExcerpt(rendered, 240)
		assert.Equal(t, `I've been in China for a month and it doesn't work & "quotes" <script>alert(1)</script>`, got)
	})

	t.Run("truncates by decoded rune count without splitting entities", func(t *testing.T) {
		rawHTML := "<p>I&#39;ve been here</p>"
		assert.Equal(t, "I've...", fetchPlainExcerpt(rawHTML, 4))
		assert.Equal(t, "I've been here", fetchPlainExcerpt(rawHTML, 14))
	})

	t.Run("handles multibyte runes and emoji", func(t *testing.T) {
		rawHTML := "<p>hello&#39;你好😂world</p>"
		assert.Equal(t, "hello'你好😂...", fetchPlainExcerpt(rawHTML, 9))
	})
}

func TestUnescapeQuestionDescriptions(t *testing.T) {
	questions := []*schema.QuestionPageResp{
		nil,
		{
			ID:          "1",
			Description: htmltext.FetchExcerpt("<p>I&#39;m planning to test &amp; &quot;verify&quot; &lt;tag&gt;</p>", "...", 240),
		},
	}

	unescapeQuestionDescriptions(questions)

	assert.Nil(t, questions[0])
	assert.Equal(t, `I'm planning to test & "verify" <tag>`, questions[1].Description)
}

func TestTemplateHTMLDoesNotDoubleEscapeDescriptions(t *testing.T) {
	gin.SetMode(gin.TestMode)

	tplFS, err := fs.Sub(ui.Template, "template")
	require.NoError(t, err)

	stubFuncs := template.FuncMap{
		"replaceHTMLTag": func(src string, _ ...string) string { return src },
		"join":           func(sep string, elems ...string) string { return strings.Join(elems, sep) },
		"templateHTML":   func(data string) template.HTML { return template.HTML(data) },
		"formatLinkNofollow": func(data string) template.HTML {
			return template.HTML(data)
		},
		"translator":                   func(_ i18n.Language, data string, _ ...any) string { return data },
		"timeFormatISO":                func(_ string, _ int64) string { return "" },
		"translatorTimeFormatLongDate": func(_ i18n.Language, _ string, _ int64) string { return "" },
		"translatorTimeFormat":         func(_ i18n.Language, _ string, _ int64) string { return "" },
		"wrapComments":                 func(_ []*schema.GetCommentResp, _ i18n.Language, _ string) map[string]any { return nil },
		"urlTitle":                     htmltext.UrlTitle,
	}

	parsedTemplates, err := template.New("").Funcs(stubFuncs).ParseFS(tplFS, "*")
	require.NoError(t, err)

	engine := gin.New()
	engine.SetHTMLTemplate(parsedTemplates)

	tc := &TemplateController{}

	metaRendered := converter.Markdown2HTML("I've been in China for a month and it doesn't work & \"quotes\" `<script>alert(1)</script>`")
	listRendered := converter.Markdown2HTML("I'm planning to visit & \"explore\" `<b>bold</b>`")

	questions := []*schema.QuestionPageResp{
		{
			ID:          "1001",
			Title:       "Test Question",
			Description: htmltext.FetchExcerpt(listRendered, "...", 240),
			Operator: &schema.QuestionPageRespOperator{
				Username:    "alice",
				DisplayName: "Alice",
			},
		},
	}
	unescapeQuestionDescriptions(questions)

	siteInfo := &schema.TemplateSiteInfoResp{
		General: &schema.SiteGeneralResp{
			Name:    "Answer",
			SiteUrl: "https://example.com",
		},
		Interface: &schema.SiteInterfaceSettingsResp{
			Language: "en_US",
			TimeZone: "UTC",
		},
		Branding:      &schema.SiteBrandingResp{},
		CustomCssHtml: &schema.SiteCustomCssHTMLResp{},
		Description:   fetchPlainExcerpt(metaRendered, 240),
		Title:         "Test Question - Answer",
		Canonical:     "https://example.com/questions/1001/test-question",
		Year:          "2026",
	}

	engine.GET("/test", func(ctx *gin.Context) {
		tc.html(ctx, http.StatusOK, "question.html", siteInfo, gin.H{
			"data":        questions,
			"useTitle":    true,
			"page":        templaterender.Paginator(1, 20, 1),
			"path":        "questions",
			"hotQuestion": []*schema.QuestionPageResp{},
		})
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	engine.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	body := rec.Body.String()

	expectedMeta := `I&#39;ve been in China for a month and it doesn&#39;t work &amp; &#34;quotes&#34; &lt;script&gt;alert(1)&lt;/script&gt;`
	assert.Contains(t, body, `<meta name="description" content="`+expectedMeta+`" data-rh="true" />`)
	assert.Contains(t, body, `<meta property="og:description" content="`+expectedMeta+`" />`)
	assert.Contains(t, body, `<meta name="twitter:description" content="`+expectedMeta+`" />`)

	expectedExcerpt := `I&#39;m planning to visit &amp; &#34;explore&#34; &lt;b&gt;bold&lt;/b&gt;`
	assert.Contains(t, body, expectedExcerpt)

	assert.NotContains(t, body, "&amp;#39;")
	assert.NotContains(t, body, "&amp;#34;")
	assert.NotContains(t, body, "&amp;quot;")
	assert.NotContains(t, body, "&amp;amp;")
	assert.NotContains(t, body, "&amp;lt;")
	assert.NotContains(t, body, "<script>alert(1)</script>")
	assert.NotContains(t, body, "<b>bold</b>")
}
