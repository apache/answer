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

package repo_test

import (
	"testing"
	"time"

	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/repo/question"
	"github.com/apache/answer/internal/repo/search_common"
	"github.com/apache/answer/internal/repo/site_info"
	"github.com/apache/answer/internal/repo/tag"
	"github.com/apache/answer/internal/repo/tag_common"
	"github.com/apache/answer/internal/repo/unique"
	"github.com/apache/answer/internal/repo/user"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/internal/service/search_parser"
	"github.com/apache/answer/internal/service/siteinfo_common"
	tagcommon "github.com/apache/answer/internal/service/tag_common"
	usercommon "github.com/apache/answer/internal/service/user_common"
	"github.com/stretchr/testify/require"
)

// A quoted phrase in the search box must find posts that contain the phrase.
func TestSearchQuotedPhrase(t *testing.T) {
	ctx := t.Context()
	ids := unique.NewUniqueIDRepo(testDataSource)
	now := time.Now()
	q := &entity.Question{
		CreatedAt: now, UpdatedAt: now, PostUpdateTime: now,
		UserID: "1", LastEditUserID: "0", RevisionID: "0",
		AcceptedAnswerID: "0", LastAnswerID: "0",
		Title:        "Running behind nginx",
		OriginalText: "How do I put a reverse proxy in front of the server?",
		ParsedText:   "<p>How do I put a reverse proxy in front of the server?</p>",
		Show:         entity.QuestionShow, Status: entity.QuestionStatusAvailable,
	}
	require.NoError(t, question.NewQuestionRepo(testDataSource, ids).AddQuestion(ctx, q))
	t.Cleanup(func() { _, _ = testDataSource.DB.ID(q.ID).Delete(&entity.Question{}) })

	siteInfo := siteinfo_common.NewSiteInfoCommonService(site_info.NewSiteInfo(testDataSource))
	repo := search_common.NewSearchRepo(testDataSource, ids,
		usercommon.NewUserCommon(user.NewUserRepo(testDataSource), nil, nil, siteInfo),
		tagcommon.NewTagCommonService(tag_common.NewTagCommonRepo(testDataSource, ids),
			tag.NewTagRelRepo(testDataSource, ids), nil, nil, siteInfo, nil))

	cond := search_parser.NewSearchParser(nil, nil).
		ParseStructure(ctx, &schema.SearchDTO{Query: `"reverse proxy"`})
	require.Equal(t, []string{`"reverse proxy"`}, cond.Words)

	for _, order := range []string{"newest", "relevance"} {
		t.Run(order, func(t *testing.T) {
			res, total, err := repo.SearchContents(ctx, cond.Words, nil, "", -1, 1, 10, order)
			require.NoError(t, err)
			require.EqualValues(t, 1, total)
			require.Len(t, res, 1)
			require.Equal(t, q.Title, res[0].Object.Title)

			res, total, err = repo.SearchQuestions(ctx, cond.Words, nil, false, -1, -1, 1, 10, order)
			require.NoError(t, err)
			require.EqualValues(t, 1, total)
			require.Len(t, res, 1)
		})
	}
}
