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

import request from '@/utils/request';

export type McpConfig = {
  writable: boolean;
  tools: Record<string, boolean>;
  available_tools: Array<{ name: string; write: boolean }>;
  enabled_capabilities: string[];
  enabled: boolean;
  type: string;
  url: string;
  http_header: string;
};

export const getMcpConfig = () => {
  return request.get<McpConfig>(`/answer/admin/api/mcp-config`);
};

export const saveMcpConfig = (
  params: Pick<McpConfig, 'enabled' | 'writable' | 'tools'>,
) => {
  return request.put(`/answer/admin/api/mcp-config`, params);
};
