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
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMCPWritesRequireBothSwitches(t *testing.T) {
	config := &SiteMCPResp{Enabled: true}
	require.True(t, config.ToolEnabled("get_questions"))
	require.False(t, config.ToolEnabled("ask_question"))
	config.Writable = true
	require.False(t, config.ToolEnabled("ask_question"))
	config.Tools = map[string]bool{"ask_question": true, "get_questions": false}
	require.True(t, config.ToolEnabled("ask_question"))
	require.False(t, config.ToolEnabled("get_questions"))
	config.Writable = false
	require.False(t, config.ToolEnabled("ask_question"))
	config.Enabled = false
	require.False(t, config.ToolEnabled("get_tags"))
	require.False(t, config.ToolEnabled("remove_question"))
	_, err := (&SiteMCPReq{Tools: map[string]bool{"remove_question": true}}).Check()
	require.Error(t, err)
}
