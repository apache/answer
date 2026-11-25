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

package schema

import (
	"github.com/apache/answer/internal/base/constant"
	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/base/validator"
	"github.com/segmentfault/pacman/errors"
)

type MCPToolCapability struct {
	Name  string `json:"name"`
	Write bool   `json:"write"`
}

func (s *SiteMCPReq) Check() ([]*validator.FormErrorField, error) {
	for name := range s.Tools {
		if _, known := constant.MCPToolKind(name); !known {
			return nil, errors.BadRequest(reason.RequestFormatError)
		}
	}
	return nil, nil
}

// ToolEnabled requires explicit opt-in for every write tool.
func (s *SiteMCPResp) ToolEnabled(name string) bool {
	write, known := constant.MCPToolKind(name)
	if !known || !s.Enabled || (write && !s.Writable) {
		return false
	}
	if enabled, exists := s.Tools[name]; exists {
		return enabled
	}
	return !write
}

func (s *SiteMCPResp) SetCapabilities() {
	s.AvailableTools = nil
	s.EnabledCapabilities = []string{}
	for _, names := range [][]string{constant.MCPReadTools, constant.MCPWriteTools} {
		for _, name := range names {
			write, _ := constant.MCPToolKind(name)
			s.AvailableTools = append(s.AvailableTools, MCPToolCapability{Name: name, Write: write})
			if s.ToolEnabled(name) {
				s.EnabledCapabilities = append(s.EnabledCapabilities, name)
			}
		}
	}
}

type ModerationPreviewRule struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

type ModerationPreview struct {
	Status string                  `json:"status"`
	Rules  []ModerationPreviewRule `json:"rules"`
}

type ContentPreview struct {
	DryRun          bool              `json:"dry_run"`
	Valid           bool              `json:"valid"`
	RequiresCaptcha bool              `json:"requires_captcha"`
	WouldCreateTags bool              `json:"would_create_tags"`
	Moderation      ModerationPreview `json:"moderation"`
}
