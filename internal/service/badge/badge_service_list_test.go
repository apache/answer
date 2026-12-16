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

package badge_test

import (
	"context"
	"math"
	"testing"

	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/internal/service/badge"
	"github.com/apache/answer/internal/service/mock"
	"github.com/apache/answer/pkg/uid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type fakeBadgeRepo struct {
	badges       []*entity.Badge
	getByIDCalls int
}

func (r *fakeBadgeRepo) GetByID(_ context.Context, id string) (*entity.Badge, bool, error) {
	r.getByIDCalls++
	for _, b := range r.badges {
		if b.ID == id {
			return b, true, nil
		}
	}
	return nil, false, nil
}

func (r *fakeBadgeRepo) GetByIDs(context.Context, []string) ([]*entity.Badge, error) {
	return nil, nil
}

func (r *fakeBadgeRepo) ListPaged(context.Context, int, int) ([]*entity.Badge, int64, error) {
	result := make([]*entity.Badge, 0)
	for _, b := range r.badges {
		if b.Status != entity.BadgeStatusDeleted {
			result = append(result, b)
		}
	}
	return result, int64(len(result)), nil
}

func (r *fakeBadgeRepo) ListActivated(context.Context, int, int) ([]*entity.Badge, int64, error) {
	return nil, 0, nil
}

func (r *fakeBadgeRepo) ListInactivated(context.Context, int, int) ([]*entity.Badge, int64, error) {
	return nil, 0, nil
}

func (r *fakeBadgeRepo) UpdateStatus(context.Context, string, int8) error { return nil }

func (r *fakeBadgeRepo) UpdateAwardCount(context.Context, string, int) error { return nil }

type fakeBadgeGroupRepo struct {
	listGroupsCalls int
}

func (r *fakeBadgeGroupRepo) ListGroups(context.Context) ([]*entity.BadgeGroup, error) {
	r.listGroupsCalls++
	return nil, nil
}

func (*fakeBadgeGroupRepo) AddGroup(context.Context, *entity.BadgeGroup) error { return nil }

const (
	activeBadgeID   = "10090000000000001"
	inactiveBadgeID = "10090000000000002"
	deletedBadgeID  = "10090000000000003"
)

func newListTestBadgeService(t *testing.T) (*badge.BadgeService, *fakeBadgeRepo, *fakeBadgeGroupRepo) {
	ctrl := gomock.NewController(t)
	siteInfo := mock.NewMockSiteInfoCommonService(ctrl)
	siteInfo.EXPECT().GetSiteGeneral(gomock.Any()).Return(&schema.SiteGeneralResp{}, nil).AnyTimes()
	repo := &fakeBadgeRepo{badges: []*entity.Badge{
		{ID: activeBadgeID, Name: "First Answer", Status: entity.BadgeStatusActive},
		{ID: inactiveBadgeID, Name: "First Question", Status: entity.BadgeStatusInactive},
		{ID: deletedBadgeID, Name: "First Vote", Status: entity.BadgeStatusDeleted},
	}}
	groupRepo := &fakeBadgeGroupRepo{}
	return badge.NewBadgeService(repo, groupRepo, nil, nil, siteInfo), repo, groupRepo
}

func TestBadgeListPagedSearchByID(t *testing.T) {
	ctx := context.Background()
	shortID := uid.EnShortID(activeBadgeID)

	tests := []struct {
		name      string
		req       *schema.GetBadgeListPagedReq
		wantTotal int64
		wantIDs   []string
	}{
		{
			name:      "short id first page",
			req:       &schema.GetBadgeListPagedReq{Query: "badge:" + shortID, Page: 1, PageSize: 10},
			wantTotal: 1,
			wantIDs:   []string{shortID},
		},
		{
			name:      "long id with spaces",
			req:       &schema.GetBadgeListPagedReq{Query: "badge: " + activeBadgeID + " ", Page: 1, PageSize: 10},
			wantTotal: 1,
			wantIDs:   []string{shortID},
		},
		{
			name:      "page out of range keeps total",
			req:       &schema.GetBadgeListPagedReq{Query: "badge:" + shortID, Page: 2, PageSize: 10},
			wantTotal: 1,
			wantIDs:   []string{},
		},
		{
			name:      "large page does not overflow the offset",
			req:       &schema.GetBadgeListPagedReq{Query: "badge:" + shortID, Page: math.MaxInt, PageSize: 10},
			wantTotal: 1,
			wantIDs:   []string{},
		},
		{
			name:      "matching status filter",
			req:       &schema.GetBadgeListPagedReq{Query: "badge:" + shortID, Status: schema.BadgeStatusActive, Page: 1, PageSize: 10},
			wantTotal: 1,
			wantIDs:   []string{shortID},
		},
		{
			name:      "mismatched status filter",
			req:       &schema.GetBadgeListPagedReq{Query: "badge:" + shortID, Status: schema.BadgeStatusInactive, Page: 1, PageSize: 10},
			wantTotal: 0,
			wantIDs:   []string{},
		},
		{
			name:      "deleted badge is hidden",
			req:       &schema.GetBadgeListPagedReq{Query: "badge:" + uid.EnShortID(deletedBadgeID), Page: 1, PageSize: 10},
			wantTotal: 0,
			wantIDs:   []string{},
		},
		{
			name:      "unknown badge",
			req:       &schema.GetBadgeListPagedReq{Query: "badge:" + uid.EnShortID("10090000000000099"), Page: 1, PageSize: 10},
			wantTotal: 0,
			wantIDs:   []string{},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			service, _, groupRepo := newListTestBadgeService(t)
			resp, total, err := service.ListPaged(ctx, tt.req)
			require.NoError(t, err)
			require.NotNil(t, resp)
			assert.Equal(t, tt.wantTotal, total)
			if len(tt.wantIDs) == 0 {
				assert.Zero(t, groupRepo.listGroupsCalls, "empty result must skip group lookup")
			}
			ids := make([]string, 0, len(resp))
			for _, r := range resp {
				ids = append(ids, r.ID)
			}
			assert.Equal(t, tt.wantIDs, ids)
		})
	}
}

func TestBadgeListPagedSearchByNamePaging(t *testing.T) {
	ctx := context.Background()
	service, _, _ := newListTestBadgeService(t)

	resp, total, err := service.ListPaged(ctx, &schema.GetBadgeListPagedReq{Query: "first", Page: 2, PageSize: 1})
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	require.Len(t, resp, 1)
	assert.Equal(t, uid.EnShortID(inactiveBadgeID), resp[0].ID)

	resp, total, err = service.ListPaged(ctx, &schema.GetBadgeListPagedReq{Query: "first", Status: schema.BadgeStatusActive, Page: 1, PageSize: 10})
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, resp, 1)
	assert.Equal(t, uid.EnShortID(activeBadgeID), resp[0].ID)

	// page omitted must not panic and falls back to the first page
	resp, total, err = service.ListPaged(ctx, &schema.GetBadgeListPagedReq{Query: "first", PageSize: 1})
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	require.Len(t, resp, 1)
	assert.Equal(t, uid.EnShortID(activeBadgeID), resp[0].ID)
}

func TestBadgeListPagedSearchByInvalidIDSkipsLookup(t *testing.T) {
	ctx := context.Background()
	for _, query := range []string{"badge:", "badge:   ", "badge:null"} {
		t.Run(query, func(t *testing.T) {
			service, repo, _ := newListTestBadgeService(t)
			resp, total, err := service.ListPaged(ctx, &schema.GetBadgeListPagedReq{Query: query, Page: 1, PageSize: 10})
			require.NoError(t, err)
			assert.Empty(t, resp)
			assert.NotNil(t, resp)
			assert.Zero(t, total)
			assert.Zero(t, repo.getByIDCalls, "invalid id must not hit the repository")
		})
	}
}
