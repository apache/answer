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

package plugin

import (
	"context"
	"errors"
	"sync"

	"github.com/apache/answer/internal/base/pluginconfig"
)

// Callers retain search providers after the discovery callback. Guard the
// actual operation and recheck readiness in case a failed reload intervened.
// A plugin that spawns its own workers must synchronize their state itself.
type searchGuard struct {
	lock     *sync.RWMutex
	provider Base
	ready    func(Base) bool
}

func newSearchGuard(p Base, ready func(Base) bool) searchGuard {
	return searchGuard{lock: pluginconfig.LockFor(p.Info().SlugName), provider: p, ready: ready}
}

var errSearchUnavailable = errors.New("search plugin configuration unavailable")

type guardedSearch struct {
	Search
	searchGuard
}

func protectSearch(p Search, guard searchGuard) Search {
	return &guardedSearch{p, guard}
}

func (s *guardedSearch) Description() SearchDesc {
	s.lock.RLock()
	defer s.lock.RUnlock()
	return s.Search.Description()
}

func (s *guardedSearch) RegisterSyncer(ctx context.Context, syncer SearchSyncer) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.ready(s.provider) {
		s.Search.RegisterSyncer(ctx, syncer)
	}
}

func (s *guardedSearch) UpdateContent(ctx context.Context, content *SearchContent) error {
	s.lock.RLock()
	defer s.lock.RUnlock()
	if !s.ready(s.provider) {
		return errSearchUnavailable
	}
	return s.Search.UpdateContent(ctx, content)
}

func (s *guardedSearch) DeleteContent(ctx context.Context, id string) error {
	s.lock.RLock()
	defer s.lock.RUnlock()
	if !s.ready(s.provider) {
		return errSearchUnavailable
	}
	return s.Search.DeleteContent(ctx, id)
}

func (s *guardedSearch) SearchContents(ctx context.Context, cond *SearchBasicCond) ([]SearchResult, int64, error) {
	s.lock.RLock()
	defer s.lock.RUnlock()
	if !s.ready(s.provider) {
		return nil, 0, errSearchUnavailable
	}
	return s.Search.SearchContents(ctx, cond)
}

func (s *guardedSearch) SearchQuestions(ctx context.Context, cond *SearchBasicCond) ([]SearchResult, int64, error) {
	s.lock.RLock()
	defer s.lock.RUnlock()
	if !s.ready(s.provider) {
		return nil, 0, errSearchUnavailable
	}
	return s.Search.SearchQuestions(ctx, cond)
}

func (s *guardedSearch) SearchAnswers(ctx context.Context, cond *SearchBasicCond) ([]SearchResult, int64, error) {
	s.lock.RLock()
	defer s.lock.RUnlock()
	if !s.ready(s.provider) {
		return nil, 0, errSearchUnavailable
	}
	return s.Search.SearchAnswers(ctx, cond)
}

type guardedVectorSearch struct {
	VectorSearch
	searchGuard
}

func protectVectorSearch(p VectorSearch, guard searchGuard) VectorSearch {
	return &guardedVectorSearch{p, guard}
}

func (s *guardedVectorSearch) Description() VectorSearchDesc {
	s.lock.RLock()
	defer s.lock.RUnlock()
	return s.VectorSearch.Description()
}

func (s *guardedVectorSearch) RegisterSyncer(ctx context.Context, syncer VectorSearchSyncer) {
	s.lock.Lock()
	defer s.lock.Unlock()
	if s.ready(s.provider) {
		s.VectorSearch.RegisterSyncer(ctx, syncer)
	}
}

func (s *guardedVectorSearch) UpdateContent(ctx context.Context, content *VectorSearchContent) error {
	s.lock.RLock()
	defer s.lock.RUnlock()
	if !s.ready(s.provider) {
		return errSearchUnavailable
	}
	return s.VectorSearch.UpdateContent(ctx, content)
}

func (s *guardedVectorSearch) DeleteContent(ctx context.Context, id string) error {
	s.lock.RLock()
	defer s.lock.RUnlock()
	if !s.ready(s.provider) {
		return errSearchUnavailable
	}
	return s.VectorSearch.DeleteContent(ctx, id)
}

func (s *guardedVectorSearch) SearchSimilar(ctx context.Context, query string, topK int) ([]VectorSearchResult, error) {
	s.lock.RLock()
	defer s.lock.RUnlock()
	if !s.ready(s.provider) {
		return nil, errSearchUnavailable
	}
	return s.VectorSearch.SearchSimilar(ctx, query, topK)
}
