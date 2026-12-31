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

package export

import "testing"

func TestNewSMTPDialerSkipsTLSVerifyOnlyForTrueValues(t *testing.T) {
	ec := &EmailConfig{
		SMTPHost:   "smtp.example.com",
		SMTPPort:   587,
		Encryption: "TLS",
	}

	for value, skipped := range map[string]bool{
		"true":  true,
		"1":     true,
		"false": false,
		"0":     false,
		"yes":   false,
		"":      false,
	} {
		t.Run("value="+value, func(t *testing.T) {
			t.Setenv("SKIP_SMTP_TLS_VERIFY", value)
			d := newSMTPDialer(ec)
			if d.SSL {
				t.Fatalf("TLS encryption left SSL enabled")
			}
			if !skipped {
				if d.TLSConfig != nil {
					t.Fatalf("SKIP_SMTP_TLS_VERIFY=%q disabled certificate verification", value)
				}
				return
			}
			if d.TLSConfig == nil || !d.TLSConfig.InsecureSkipVerify {
				t.Fatalf("SKIP_SMTP_TLS_VERIFY=%q did not skip certificate verification", value)
			}
			if d.TLSConfig.ServerName != ec.SMTPHost {
				t.Fatalf("TLS ServerName=%q, want %q", d.TLSConfig.ServerName, ec.SMTPHost)
			}
		})
	}
}
