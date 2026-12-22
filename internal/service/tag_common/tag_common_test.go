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

package tag_common

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNormalizeSlugName(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "cts", want: "cts"},
		{in: "CTS", want: "cts"},
		{in: "react-native", want: "react-native"},
		{in: "Foo Bar", want: "foo-bar"},
		{in: "a  b", want: "a--b"},
		{in: "C++", want: "c++"},
		{in: "C#", want: "c#"},
		{in: "Node.js", want: "node.js"},
		{in: "my_tag", want: "my_tag"},
		{in: "日本語", want: "日本語"},
		{in: "", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			assert.Equal(t, tt.want, NormalizeSlugName(tt.in))
		})
	}
}
