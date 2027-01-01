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
	"github.com/apache/answer/internal/repo/answer"
	"github.com/apache/answer/internal/repo/question"
	"github.com/apache/answer/internal/repo/search_common"
	"github.com/apache/answer/internal/repo/site_info"
	"github.com/apache/answer/internal/repo/tag"
	"github.com/apache/answer/internal/repo/tag_common"
	"github.com/apache/answer/internal/repo/unique"
	"github.com/apache/answer/internal/repo/user"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/internal/service/siteinfo_common"
	tagcommon "github.com/apache/answer/internal/service/tag_common"
	usercommon "github.com/apache/answer/internal/service/user_common"
	"github.com/stretchr/testify/require"
)

// The author and score filters also apply when the search is limited to questions or to answers.
func TestSearchUserAndScoreWithType(t *testing.T) {
	ctx := t.Context()
	ids := unique.NewUniqueIDRepo(testDataSource)
	now := time.Now()
	const word = "xylophone"

	addQuestion := func(userID string, votes int) *entity.Question {
		q := &entity.Question{
			CreatedAt: now, UpdatedAt: now, PostUpdateTime: now,
			UserID: userID, LastEditUserID: "0", RevisionID: "0",
			AcceptedAnswerID: "0", LastAnswerID: "0",
			Title: "How to tune a " + word, OriginalText: "text", ParsedText: "<p>text</p>",
			VoteCount: votes, Show: entity.QuestionShow, Status: entity.QuestionStatusAvailable,
		}
		require.NoError(t, question.NewQuestionRepo(testDataSource, ids).AddQuestion(ctx, q))
		t.Cleanup(func() { _, _ = testDataSource.DB.ID(q.ID).Delete(&entity.Question{}) })
		return q
	}
	addAnswer := func(questionID, userID string, votes int) *entity.Answer {
		a := &entity.Answer{
			CreatedAt: now, UpdatedAt: now, QuestionID: questionID,
			UserID: userID, LastEditUserID: "0", RevisionID: "0",
			OriginalText: "Use a " + word + " tuner", ParsedText: "<p>text</p>",
			VoteCount: votes, Accepted: schema.AnswerAcceptedFailed, Status: entity.AnswerStatusAvailable,
		}
		require.NoError(t, answer.NewAnswerRepo(testDataSource, ids, nil, nil).AddAnswer(ctx, a))
		t.Cleanup(func() { _, _ = testDataSource.DB.ID(a.ID).Delete(&entity.Answer{}) })
		return a
	}
	q1, q2 := addQuestion("1", 0), addQuestion("2", 5)
	a1, a2 := addAnswer(q1.ID, "1", 5), addAnswer(q1.ID, "2", 0)

	siteInfo := siteinfo_common.NewSiteInfoCommonService(site_info.NewSiteInfo(testDataSource))
	repo := search_common.NewSearchRepo(testDataSource, ids,
		usercommon.NewUserCommon(user.NewUserRepo(testDataSource), nil, nil, siteInfo),
		tagcommon.NewTagCommonService(tag_common.NewTagCommonRepo(testDataSource, ids),
			tag.NewTagRelRepo(testDataSource, ids), nil, nil, siteInfo, nil))

	tests := []struct {
		name          string
		userID        string
		votes         int
		questionFound []string
		answerFound   []string
	}{
		{"no filter", "", -1, []string{q1.ID, q2.ID}, []string{a1.ID, a2.ID}},
		{"user", "1", -1, []string{q1.ID}, []string{a1.ID}},
		{"score at least 3", "", 3, []string{q2.ID}, []string{a1.ID}},
		{"score 0", "", 0, []string{q1.ID}, []string{a2.ID}},
		{"user and score", "2", 3, []string{q2.ID}, nil},
	}
	check := func(t *testing.T, want []string, res []*schema.SearchResult, total int64, err error) {
		t.Helper()
		require.NoError(t, err)
		var got []string
		for _, r := range res {
			got = append(got, r.Object.ID)
		}
		require.ElementsMatch(t, want, got)
		require.EqualValues(t, len(want), total)
	}
	for _, tt := range tests {
		for _, order := range []string{"newest", "relevance"} {
			t.Run(tt.name+"/"+order, func(t *testing.T) {
				res, total, err := repo.SearchQuestions(ctx, []string{word}, nil, tt.userID, tt.votes, false, -1, -1, 1, 10, order)
				check(t, tt.questionFound, res, total, err)
				res, total, err = repo.SearchAnswers(ctx, []string{word}, nil, tt.userID, tt.votes, false, "", 1, 10, order)
				check(t, tt.answerFound, res, total, err)
			})
		}
	}
}
