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
	"context"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/pkg/obj"
	"github.com/apache/answer/pkg/uid"
	"github.com/segmentfault/pacman/errors"
)

type mcpObject struct {
	id, kind, owner, questionID, title, content string
	status                                      int
	tags                                        []*schema.TagItem
}

func (c *MCPController) resolveMCPObject(ctx context.Context, id, userID string, admin bool) (*mcpObject, error) {
	id = uid.DeShortID(id)
	kind, err := obj.GetObjectTypeStrByObjectID(id)
	if err != nil {
		return nil, errors.NotFound(reason.ObjectNotFound)
	}
	result := &mcpObject{id: id, kind: kind}
	var visibility schema.SimpleObjectInfo
	switch kind {
	case constant.QuestionObjectType:
		question, err := c.questioncommon.Info(ctx, id, userID)
		if err != nil || question == nil {
			return nil, errors.NotFound(reason.QuestionNotFound)
		}
		result.owner, result.questionID, result.title, result.content, result.status = question.UserID, question.ID, question.Title, question.Content, question.Status
		for _, tag := range question.Tags {
			result.tags = append(result.tags, &schema.TagItem{SlugName: tag.SlugName, DisplayName: tag.DisplayName})
		}
		visibility = schema.SimpleObjectInfo{ObjectType: kind, ObjectCreatorUserID: question.UserID, QuestionCreatorUserID: question.UserID, QuestionStatus: question.Status, QuestionShow: question.Show}
	case constant.AnswerObjectType:
		answer, exists, err := c.answerRepo.GetAnswer(ctx, id)
		if err != nil || !exists {
			return nil, errors.NotFound(reason.AnswerNotFound)
		}
		question, err := c.questioncommon.Info(ctx, answer.QuestionID, userID)
		if err != nil || question == nil {
			return nil, errors.NotFound(reason.QuestionNotFound)
		}
		result.owner, result.questionID, result.content, result.status = answer.UserID, answer.QuestionID, answer.OriginalText, answer.Status
		visibility = schema.SimpleObjectInfo{ObjectType: kind, ObjectCreatorUserID: answer.UserID, QuestionCreatorUserID: question.UserID, QuestionStatus: question.Status, QuestionShow: question.Show, AnswerStatus: answer.Status}
	default:
		return nil, errors.NotFound(reason.ObjectNotFound)
	}
	visibility.ObjectID = id
	visibility.QuestionID = result.questionID
	if kind == constant.AnswerObjectType {
		visibility.AnswerID = id
	}
	if err := visibility.CheckVisibility(userID, admin); err != nil {
		return nil, err
	}
	if visibility.IsDeleted() {
		return nil, errors.NotFound(reason.ObjectNotFound)
	}
	return result, nil
}
