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

package migrations

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"xorm.io/xorm"
)

func TestUpdateDefaultSEORobotsRemovesAPIDisallow(t *testing.T) {
	x, err := xorm.NewEngine("sqlite", ":memory:")
	require.NoError(t, err)
	defer func() {
		_ = x.Close()
	}()
	require.NoError(t, x.Sync(new(entity.SiteInfo)))

	legacyRobots := strings.Replace(
		defaultSEORobotTxt,
		"\nDisallow: /*?code*",
		"\nDisallow: /answer/api\nDisallow: /*?code*",
		1,
	) + "https://example.com/sitemap.xml"
	legacyContent := `{"permalink":1,"robots":` + mustMarshalJSON(t, legacyRobots) + `,"custom":"preserve"}`
	_, err = x.Insert(&entity.SiteInfo{Type: "seo", Content: string(legacyContent), Status: 1})
	require.NoError(t, err)

	require.NoError(t, updateDefaultSEORobots(context.Background(), x))

	seo := &entity.SiteInfo{}
	exists, err := x.Where("type = ?", "seo").Get(seo)
	require.NoError(t, err)
	require.True(t, exists)
	var settings map[string]json.RawMessage
	require.NoError(t, json.Unmarshal([]byte(seo.Content), &settings))
	var updatedRobots string
	require.NoError(t, json.Unmarshal(settings["robots"], &updatedRobots))
	assert.Equal(t, defaultSEORobotTxt+"https://example.com/sitemap.xml", updatedRobots)
	assert.JSONEq(t, `"preserve"`, string(settings["custom"]))
}

func TestUpdateDefaultSEORobotsPreservesCustomRules(t *testing.T) {
	x, err := xorm.NewEngine("sqlite", ":memory:")
	require.NoError(t, err)
	defer func() {
		_ = x.Close()
	}()
	require.NoError(t, x.Sync(new(entity.SiteInfo)))

	customRobots := strings.Replace(
		defaultSEORobotTxt,
		"\nDisallow: /*?code*",
		"\nDisallow: /answer/api\nDisallow: /*?code*",
		1,
	)
	customRobots = strings.Replace(customRobots, "\nDisallow: /search", "\nDisallow: /private\nDisallow: /search", 1)
	content, err := json.Marshal(schema.SiteSeoReq{Permalink: 1, Robots: customRobots + "https://example.com/sitemap.xml"})
	require.NoError(t, err)
	_, err = x.Insert(&entity.SiteInfo{Type: "seo", Content: string(content), Status: 1})
	require.NoError(t, err)

	require.NoError(t, updateDefaultSEORobots(context.Background(), x))

	seo := &entity.SiteInfo{}
	_, err = x.Where("type = ?", "seo").Get(seo)
	require.NoError(t, err)
	assert.JSONEq(t, string(content), seo.Content)
}

func TestUpdateDefaultSEORobotsWithoutSEOConfig(t *testing.T) {
	x, err := xorm.NewEngine("sqlite", ":memory:")
	require.NoError(t, err)
	defer func() {
		_ = x.Close()
	}()
	require.NoError(t, x.Sync(new(entity.SiteInfo)))

	require.NoError(t, updateDefaultSEORobots(context.Background(), x))
}

func mustMarshalJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	require.NoError(t, err)
	return string(encoded)
}
