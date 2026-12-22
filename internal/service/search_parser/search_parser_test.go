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

package search_parser

import (
	"context"
	"testing"

	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/internal/service/mock"
	"github.com/apache/answer/internal/service/tag_common"
	usercommon "github.com/apache/answer/internal/service/user_common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
)

type usernameRepo struct {
	usercommon.UserRepo
	users map[string]*entity.User
}

func (r *usernameRepo) GetByUsername(_ context.Context, username string) (*entity.User, bool, error) {
	user, ok := r.users[username]
	return user, ok, nil
}

// tagSlugRepo looks tags up by slug name the way the real repository does:
// it compares against stored (already normalized) slug names and does not
// normalize the given name itself.
type tagSlugRepo struct {
	tag_common.TagCommonRepo
	tags map[string]*entity.Tag
}

func (r *tagSlugRepo) GetTagBySlugName(_ context.Context, slugName string) (*entity.Tag, bool, error) {
	tag, ok := r.tags[slugName]
	return tag, ok, nil
}

type tagSynonymRepo struct {
	tag_common.TagRepo
	synonyms map[string][]string
}

func (r *tagSynonymRepo) GetIDsByMainTagId(_ context.Context, mainTagID string) ([]string, error) {
	return r.synonyms[mainTagID], nil
}

func TestParseStructureTags(t *testing.T) {
	ctrl := gomock.NewController(t)
	siteInfo := mock.NewMockSiteInfoCommonService(ctrl)
	siteInfo.EXPECT().GetSiteTag(gomock.Any()).Return(&schema.SiteTagsResp{}, nil).AnyTimes()
	tagRepo := &tagSlugRepo{tags: map[string]*entity.Tag{
		"cts":          {ID: "1", SlugName: "cts"},
		"react-native": {ID: "2", SlugName: "react-native"},
		"c++":          {ID: "3", SlugName: "c++"},
		"c#":           {ID: "4", SlugName: "c#"},
		"node.js":      {ID: "5", SlugName: "node.js"},
		"日本語":          {ID: "6", SlugName: "日本語"},
		"foo-bar":      {ID: "7", SlugName: "foo-bar"},
		"my_tag":       {ID: "8", SlugName: "my_tag"},
		"nodejs":       {ID: "9", SlugName: "nodejs", MainTagID: 5, MainTagSlugName: "node.js"},
	}}
	synonymRepo := &tagSynonymRepo{synonyms: map[string][]string{"5": {"9"}}}
	tagCommon := tag_common.NewTagCommonService(tagRepo, nil, synonymRepo, nil, siteInfo, nil)
	sp := NewSearchParser(tagCommon, nil)

	tests := []struct {
		query     string
		wantTags  [][]string
		wantWords []string
	}{
		{query: "[cts]", wantTags: [][]string{{"1"}}},
		{query: "[react-native]", wantTags: [][]string{{"2"}}},
		{query: "[react-native] timing", wantTags: [][]string{{"2"}}, wantWords: []string{"timing"}},
		{query: "[c++]", wantTags: [][]string{{"3"}}},
		{query: "[c#]", wantTags: [][]string{{"4"}}},
		{query: "[日本語]", wantTags: [][]string{{"6"}}},
		{query: "[my_tag]", wantTags: [][]string{{"8"}}},
		{query: "[CTS]", wantTags: [][]string{{"1"}}},
		{query: "[Foo Bar]", wantTags: [][]string{{"7"}}},
		{query: "[node.js]", wantTags: [][]string{{"5", "9"}}},
		{query: "[nodejs]", wantTags: [][]string{{"9", "5"}}},
		{query: "[cts] [c++]", wantTags: [][]string{{"1"}, {"3"}}},
		{query: "[unknown-tag] timing", wantTags: [][]string{}, wantWords: []string{"timing"}},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			// Run the query through validation first, as the HTTP handler does.
			dto := &schema.SearchDTO{Query: tt.query}
			_, err := dto.Check()
			require.NoError(t, err)

			cond := sp.ParseStructure(context.Background(), dto)
			assert.Equal(t, tt.wantTags, cond.Tags)
			assert.ElementsMatch(t, tt.wantWords, cond.Words)
		})
	}
}

func TestParseStructureTagLooksLikeFilter(t *testing.T) {
	ctrl := gomock.NewController(t)
	siteInfo := mock.NewMockSiteInfoCommonService(ctrl)
	siteInfo.EXPECT().GetSiteTag(gomock.Any()).Return(&schema.SiteTagsResp{}, nil).AnyTimes()
	siteInfo.EXPECT().FormatAvatar(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(&schema.AvatarInfo{}).AnyTimes()
	// Tag names cannot contain ':', but users can still type a filter inside
	// brackets. It must not activate the filter.
	tagRepo := &tagSlugRepo{tags: map[string]*entity.Tag{}}
	tagCommon := tag_common.NewTagCommonService(tagRepo, nil, &tagSynonymRepo{}, nil, siteInfo, nil)
	userRepo := &usernameRepo{users: map[string]*entity.User{}}
	sp := NewSearchParser(tagCommon, usercommon.NewUserCommon(userRepo, nil, nil, siteInfo))

	// noFilter is a condition in which no advanced-search filter is active.
	noFilter := &schema.SearchCondition{
		VoteAmount: -1, Views: -1, AnswerAmount: -1, Tags: [][]string{}, Words: []string{"database"},
	}
	tests := []struct {
		query string
		want  *schema.SearchCondition
	}{
		{query: "[score:3] database", want: noFilter},
		{query: "[user:me] database", want: noFilter},
		{query: "[answers:0] database", want: noFilter},
		{query: "[is:question] database", want: noFilter},
		{
			// The same filters outside brackets still apply.
			query: "[score:3] score:5 user:me database",
			want: &schema.SearchCondition{
				VoteAmount: 5, Views: -1, AnswerAmount: -1, UserID: "u1",
				Tags: [][]string{}, Words: []string{"database"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			dto := &schema.SearchDTO{Query: tt.query, UserID: "u1"}
			_, err := dto.Check()
			require.NoError(t, err)

			cond := sp.ParseStructure(context.Background(), dto)
			assert.Equal(t, tt.want, cond)
		})
	}
}

func TestParseStructureUser(t *testing.T) {
	ctrl := gomock.NewController(t)
	siteInfo := mock.NewMockSiteInfoCommonService(ctrl)
	siteInfo.EXPECT().FormatAvatar(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
		Return(&schema.AvatarInfo{}).AnyTimes()
	repo := &usernameRepo{users: map[string]*entity.User{
		"melissa": {ID: "2", Username: "melissa"},
	}}
	sp := NewSearchParser(nil, usercommon.NewUserCommon(repo, nil, nil, siteInfo))

	tests := []struct {
		query     string
		wantUser  string
		wantWords []string
	}{
		{query: "user:me", wantUser: "1"},
		{query: "user:me service", wantUser: "1", wantWords: []string{"service"}},
		{query: "user:melissa", wantUser: "2"},
		{query: "user:melissa service", wantUser: "2", wantWords: []string{"service"}},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			cond := sp.ParseStructure(context.Background(), &schema.SearchDTO{Query: tt.query, UserID: "1"})
			assert.Equal(t, tt.wantUser, cond.UserID)
			assert.ElementsMatch(t, tt.wantWords, cond.Words)
		})
	}
}
