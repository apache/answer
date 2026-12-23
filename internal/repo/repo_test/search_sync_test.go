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
	"context"
	"testing"
	"time"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/repo/answer"
	"github.com/apache/answer/internal/repo/question"
	"github.com/apache/answer/internal/repo/search_sync"
	"github.com/apache/answer/internal/repo/unique"
	"github.com/apache/answer/internal/repo/vector_search_sync"
	"github.com/apache/answer/pkg/uid"
	"github.com/apache/answer/plugin"
	"github.com/stretchr/testify/require"
)

// Exercise both queries on the selected database driver. MySQL reserves SHOW.
func TestSearchSyncQuestionPages(t *testing.T) {
	questions, err := search_sync.NewPluginSyncer(testDataSource).GetQuestionsPage(t.Context(), 1, 10)
	require.NoError(t, err)
	vectors, err := vector_search_sync.NewPluginSyncer(testDataSource).GetQuestionsPage(t.Context(), 1, 10)
	require.NoError(t, err)
	require.NotEmpty(t, questions)
	require.Len(t, vectors, len(questions))
}

type answerIndex struct {
	plugin.Search
	docs map[string]*plugin.SearchContent
}

func (idx *answerIndex) UpdateContent(_ context.Context, doc *plugin.SearchContent) error {
	idx.docs[doc.ObjectID] = doc
	return nil
}

func (idx *answerIndex) DeleteContent(_ context.Context, id string) error {
	delete(idx.docs, id)
	return nil
}

func TestAnswerSearchUpdates(t *testing.T) {
	ctx := t.Context()
	ids := unique.NewUniqueIDRepo(testDataSource)
	questions := question.NewQuestionRepo(testDataSource, ids)
	answers := answer.NewAnswerRepo(testDataSource, ids, nil, nil)
	now := time.Now()
	q := &entity.Question{
		CreatedAt: now, UpdatedAt: now, PostUpdateTime: now,
		UserID: "1", LastEditUserID: "0", RevisionID: "0",
		AcceptedAnswerID: "0", LastAnswerID: "0",
		Title: "Search question", OriginalText: "Body", ParsedText: "Body",
		Show: entity.QuestionShow, Status: entity.QuestionStatusAvailable,
	}
	require.NoError(t, questions.AddQuestion(ctx, q))
	t.Cleanup(func() { _, _ = testDataSource.DB.ID(q.ID).Delete(&entity.Question{}) })

	idx := &answerIndex{docs: make(map[string]*plugin.SearchContent)}
	original := plugin.CallSearch
	t.Cleanup(func() { plugin.CallSearch = original })
	plugin.CallSearch = func(fn plugin.Caller[plugin.Search]) error { return fn(idx) }

	for _, mode := range []string{"long", "short"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.WithValue(t.Context(), constant.ShortIDContextKey, mode == "short")
			a := &entity.Answer{
				QuestionID: q.ID, UserID: "1", LastEditUserID: "0", RevisionID: "0",
				UpdatedAt: now, OriginalText: "Original", ParsedText: "Original",
				Status: entity.AnswerStatusAvailable,
			}
			require.NoError(t, answers.AddAnswer(ctx, a))
			id := uid.DeShortID(a.ID)
			t.Cleanup(func() { _, _ = testDataSource.DB.ID(id).Delete(&entity.Answer{}) })
			require.Contains(t, idx.docs, id)
			require.Equal(t, q.ID, idx.docs[id].QuestionID)
			require.Equal(t, q.Title, idx.docs[id].Title)
			require.Equal(t, "Original", idx.docs[id].Content)

			a.OriginalText = "Updated"
			require.NoError(t, answers.UpdateAnswer(ctx, a, []string{"original_text"}))
			require.Equal(t, "Updated", idx.docs[id].Content)
			require.NoError(t, answers.RemoveAnswer(ctx, id))
			require.NotContains(t, idx.docs, id)
			require.NoError(t, answers.RecoverAnswer(ctx, id))
			require.Contains(t, idx.docs, id)
			require.Equal(t, "Updated", idx.docs[id].Content)
		})
	}
}
