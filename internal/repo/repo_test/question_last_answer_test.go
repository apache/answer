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

	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/repo/answer"
	"github.com/apache/answer/internal/repo/question"
	"github.com/apache/answer/internal/repo/unique"
	questioncommon "github.com/apache/answer/internal/service/question_common"
	"github.com/stretchr/testify/require"
)

func TestUpdateAnswerCountKeepsLastAnswerAvailable(t *testing.T) {
	ctx := context.Background()
	questionRepo := question.NewQuestionRepo(testDataSource, unique.NewUniqueIDRepo(testDataSource))
	answerRepo := answer.NewAnswerRepo(testDataSource, nil, nil, nil)
	questionCommon := questioncommon.NewQuestionCommon(questionRepo, answerRepo,
		nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, testDataSource)

	q := &entity.Question{
		UserID:       "last-answer-question-owner",
		Title:        "last answer question",
		OriginalText: "last answer question",
		ParsedText:   "last answer question",
		Status:       entity.QuestionStatusAvailable,
		Show:         entity.QuestionShow,
	}
	require.NoError(t, questionRepo.AddQuestion(ctx, q))

	base := time.Now().Add(-time.Hour)
	newAnswer := func(userID string, status int, offset time.Duration) *entity.Answer {
		a := &entity.Answer{
			QuestionID:   q.ID,
			UserID:       userID,
			OriginalText: "answer",
			ParsedText:   "answer",
			Status:       status,
			CreatedAt:    base.Add(offset),
			UpdatedAt:    base.Add(offset),
		}
		_, err := testDataSource.DB.Context(ctx).Insert(a)
		require.NoError(t, err)
		return a
	}
	older := newAnswer("last-answer-older", entity.AnswerStatusAvailable, time.Minute)
	newer := newAnswer("last-answer-newer", entity.AnswerStatusAvailable, 2*time.Minute)
	answers := []*entity.Answer{older, newer}
	t.Cleanup(func() {
		for _, item := range answers {
			_, _ = testDataSource.DB.Context(ctx).ID(item.ID).Delete(&entity.Answer{})
		}
		_, _ = testDataSource.DB.Context(ctx).ID(q.ID).Delete(&entity.Question{})
	})

	lastAnswerID := func() string {
		got, exist, err := questionRepo.GetQuestion(ctx, q.ID)
		require.NoError(t, err)
		require.True(t, exist)
		return got.LastAnswerID
	}

	// Same steps as posting the newer answer.
	require.NoError(t, questionCommon.UpdateAnswerCount(ctx, q.ID))
	require.NoError(t, questionCommon.UpdateLastAnswer(ctx, q.ID, newer.ID))
	require.Equal(t, newer.ID, lastAnswerID())

	// Deleting the newest answer must point the question back at the
	// newest answer that is still visible, not at the deleted one.
	require.NoError(t, answerRepo.RemoveAnswer(ctx, newer.ID))
	require.NoError(t, questionCommon.UpdateAnswerCount(ctx, q.ID))
	require.Equal(t, older.ID, lastAnswerID())

	// An answer waiting for review is not shown yet, so it can't be the last answer.
	pending := newAnswer("last-answer-pending", entity.AnswerStatusPending, 3*time.Minute)
	answers = append(answers, pending)
	require.NoError(t, questionCommon.UpdateAnswerCount(ctx, q.ID))
	require.Equal(t, older.ID, lastAnswerID())

	// Restoring the deleted answer makes it the last answer again.
	require.NoError(t, answerRepo.RecoverAnswer(ctx, newer.ID))
	require.NoError(t, questionCommon.UpdateAnswerCount(ctx, q.ID))
	require.Equal(t, newer.ID, lastAnswerID())

	// With no visible answers left, the question has no last answer.
	require.NoError(t, answerRepo.RemoveAnswer(ctx, newer.ID))
	require.NoError(t, answerRepo.RemoveAnswer(ctx, older.ID))
	require.NoError(t, questionCommon.UpdateAnswerCount(ctx, q.ID))
	require.Equal(t, "0", lastAnswerID())
}
