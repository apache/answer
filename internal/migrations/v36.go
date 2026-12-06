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

	"github.com/apache/answer/internal/entity"
	"xorm.io/xorm"
)

const seoSitemapMarker = "\n\nSitemap: "

func updateDefaultSEORobots(ctx context.Context, x *xorm.Engine) error {
	seo := &entity.SiteInfo{}
	exists, err := x.Context(ctx).Where("type = ?", "seo").Get(seo)
	if err != nil || !exists {
		return err
	}

	var settings map[string]json.RawMessage
	if err := json.Unmarshal([]byte(seo.Content), &settings); err != nil {
		return err
	}

	robotsJSON, exists := settings["robots"]
	if !exists {
		return nil
	}
	var robots string
	if err := json.Unmarshal(robotsJSON, &robots); err != nil {
		return err
	}

	robots, changed := removeAPIDisallowFromDefaultRobots(robots)
	if !changed {
		return nil
	}

	settings["robots"], err = json.Marshal(robots)
	if err != nil {
		return err
	}
	content, err := json.Marshal(&settings)
	if err != nil {
		return err
	}

	_, err = x.Context(ctx).ID(seo.ID).Cols("content").Update(&entity.SiteInfo{Content: string(content)})
	return err
}

func removeAPIDisallowFromDefaultRobots(robots string) (string, bool) {
	defaultRules, found := strings.CutSuffix(defaultSEORobotTxt, seoSitemapMarker)
	if !found {
		return robots, false
	}

	const codeDisallow = "\nDisallow: /*?code*"
	legacyRules := strings.Replace(defaultRules, codeDisallow, "\nDisallow: /answer/api"+codeDisallow, 1)
	if legacyRules == defaultRules {
		return robots, false
	}

	rules, sitemap, found := strings.Cut(robots, seoSitemapMarker)
	if !found || rules != legacyRules || strings.Contains(sitemap, "\n") {
		return robots, false
	}

	return defaultRules + seoSitemapMarker + sitemap, true
}
