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

package user_admin

import (
	"context"
	"testing"
	"time"

	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/internal/service/apikey"
	"github.com/apache/answer/internal/service/auth"
	pat "github.com/apache/answer/internal/service/personal_access_token"
	"github.com/stretchr/testify/require"
)

func TestUpdateUserStatusRevokesCredentials(t *testing.T) {
	for _, tc := range []struct {
		status            string
		wantRevokedUserID string
	}{
		{constant.UserSuspended, "42"},
		{constant.UserInactive, "42"},
		{constant.UserNormal, ""},
	} {
		t.Run(tc.status, func(t *testing.T) {
			repo := &statusChangeRepo{}
			service := &UserAdminService{
				userRepo:                   repo,
				apiKeyRepo:                 repo,
				authService:                auth.NewAuthService(repo, repo),
				personalAccessTokenService: pat.NewService(repo),
			}
			err := service.UpdateUserStatus(t.Context(), &schema.UpdateUserStatusReq{
				UserID: "42", LoginUserID: "1", Status: tc.status,
			})
			require.NoError(t, err)
			require.Equal(t, tc.wantRevokedUserID, repo.revokedPATsFor)
			require.Equal(t, tc.wantRevokedUserID, repo.revokedKeysFor)
			require.Equal(t, tc.wantRevokedUserID, repo.removedSessionsFor)
		})
	}
}

type statusChangeRepo struct {
	UserAdminRepo
	apikey.APIKeyRepo
	auth.AuthRepo
	pat.Repository
	revokedPATsFor, revokedKeysFor, removedSessionsFor string
}

func (*statusChangeRepo) GetUserInfo(_ context.Context, userID string) (*entity.User, bool, error) {
	return &entity.User{ID: userID, Status: entity.UserStatusAvailable, MailStatus: entity.EmailStatusAvailable, Rank: 1}, true, nil
}

func (*statusChangeRepo) UpdateUserStatus(context.Context, string, int, int, string, time.Time) error {
	return nil
}

func (r *statusChangeRepo) DeleteAPIKeysByUserID(_ context.Context, userID string) error {
	r.revokedKeysFor = userID
	return nil
}

func (r *statusChangeRepo) RemoveUserTokens(_ context.Context, userID, _ string) {
	r.removedSessionsFor = userID
}

func (r *statusChangeRepo) RevokeAllByUserID(_ context.Context, userID string, _ time.Time) error {
	r.revokedPATsFor = userID
	return nil
}
