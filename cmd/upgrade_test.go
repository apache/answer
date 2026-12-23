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

package answercmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestUpgradeFailureExitCode(t *testing.T) {
	if dir := os.Getenv("ANSWER_UPGRADE_TEST_DIR"); dir != "" {
		os.Args = []string{"answer", "upgrade", "-C", dir}
		Execute()
		return
	}
	dir := t.TempDir()
	run := func(t *testing.T, want string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestUpgradeFailureExitCode$")
		cmd.Env = append(os.Environ(), "ANSWER_UPGRADE_TEST_DIR="+dir, "SITE_ADDR=", "SWAGGER_HOST=", "SWAGGER_ADDRESS_PORT=")
		out, err := cmd.CombinedOutput()
		var exit *exec.ExitError
		require.ErrorAs(t, err, &exit)
		require.Equal(t, 1, exit.ExitCode(), string(out))
		require.Contains(t, string(out), want)
		require.NotContains(t, string(out), "upgrade done")
	}
	run(t, "read config failed")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "conf"), 0o700))
	config := []byte("data:\n  database:\n    driver: nonexistent-driver\n  cache:\n    file_path: ''\n")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "conf", "config.yaml"), config, 0o600))
	run(t, "migrate failed")
}
