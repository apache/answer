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

package handler

import (
	"context"

	"github.com/apache/answer/internal/base/constant"
	"github.com/gin-gonic/gin"
)

// ServiceContext snapshots presentation settings onto the standard request
// context. Services and database queries must not retain Gin's pooled context.
func ServiceContext(ctx *gin.Context) context.Context {
	result := context.WithValue(ctx.Request.Context(), constant.AcceptLanguageContextKey, GetLangByCtx(ctx))
	return context.WithValue(result, constant.ShortIDContextKey, GetEnableShortID(ctx))
}
