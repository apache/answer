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

package review

import (
	"testing"

	"github.com/apache/answer/plugin"
	"github.com/stretchr/testify/require"
)

type legacyPreviewFixture struct {
	name  string
	calls int
}

func (f *legacyPreviewFixture) Info() plugin.Info { return plugin.Info{SlugName: f.name} }
func (f *legacyPreviewFixture) Review(*plugin.ReviewContent) *plugin.ReviewResult {
	f.calls++
	return &plugin.ReviewResult{Approved: true}
}

type supportedPreviewFixture struct {
	*legacyPreviewFixture
	previews int
	decision *plugin.ReviewResult
}

func (f *supportedPreviewFixture) PreviewReview(*plugin.ReviewContent) (*plugin.ReviewResult, error) {
	f.previews++
	return f.decision, nil
}

func TestPreviewNeverCallsLegacyReviewers(t *testing.T) {
	fixture := &legacyPreviewFixture{name: "legacy"}
	result := previewReviewContent(&plugin.ReviewContent{}, func(call func(plugin.Reviewer) error) error { return call(fixture) })
	require.Equal(t, "unknown", result.Status)
	require.Zero(t, fixture.calls)
	require.Equal(t, "reviewer_does_not_support_side_effect_free_preview", result.Rules[0].Reason)
}

func TestPreviewPreservesFirstReviewerDecision(t *testing.T) {
	first := &supportedPreviewFixture{legacyPreviewFixture: &legacyPreviewFixture{name: "first"}, decision: &plugin.ReviewResult{ReviewStatus: plugin.ReviewStatusNeedReview, Reason: "fixture_rule"}}
	second := &supportedPreviewFixture{legacyPreviewFixture: &legacyPreviewFixture{name: "second"}, decision: &plugin.ReviewResult{ReviewStatus: plugin.ReviewStatusDeleteDirectly}}
	result := previewReviewContent(&plugin.ReviewContent{}, func(call func(plugin.Reviewer) error) error {
		if err := call(first); err != nil {
			return err
		}
		return call(second)
	})
	require.Equal(t, "pending", result.Status)
	require.Equal(t, "fixture_rule", result.Rules[0].Reason)
	require.Equal(t, "not_evaluated", result.Rules[1].Status)
	require.Equal(t, 1, first.previews)
	require.Zero(t, second.previews)
	require.Zero(t, first.calls)
	require.Zero(t, second.calls)
}
