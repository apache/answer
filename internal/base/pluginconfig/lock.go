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

// Package pluginconfig synchronizes access to process-wide plugin instances.
package pluginconfig

import "sync"

var locks sync.Map // plugin slug -> *sync.RWMutex

// LockFor returns the lock shared by a plugin's configuration callbacks and
// readers. Different plugin instances can be configured independently.
func LockFor(slug string) *sync.RWMutex {
	if lock, ok := locks.Load(slug); ok {
		return lock.(*sync.RWMutex)
	}
	lock, _ := locks.LoadOrStore(slug, new(sync.RWMutex))
	return lock.(*sync.RWMutex)
}

// Read protects a synchronous plugin call from concurrent configuration changes.
func Read(slug string, fn func()) {
	lock := LockFor(slug)
	lock.RLock()
	defer lock.RUnlock()
	fn()
}
