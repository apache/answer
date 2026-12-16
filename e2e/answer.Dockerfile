# Licensed to the Apache Software Foundation (ASF) under one
# or more contributor license agreements.  See the NOTICE file
# distributed with this work for additional information
# regarding copyright ownership.  The ASF licenses this file
# to you under the Apache License, Version 2.0 (the
# "License"); you may not use this file except in compliance
# with the License.  You may obtain a copy of the License at
#
#   http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing,
# software distributed under the License is distributed on an
# "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
# KIND, either express or implied.  See the License for the
# specific language governing permissions and limitations
# under the License.

FROM node:22-bookworm AS ui
WORKDIR /src/ui
RUN corepack enable && corepack prepare pnpm@9.7.0 --activate
COPY ui/ ./
COPY configs/ /src/configs/
COPY i18n/ /src/i18n/
RUN pnpm pre-install && pnpm build && pnpm run test --maxWorkers=1

FROM golang:1.25-bookworm AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
COPY --from=ui /src/ui/build ./ui/build
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    ANSWER_VERSION="$(sed -n 's/^VERSION=//p' Makefile)" \
    && CGO_ENABLED=0 go build -tags 'bindata timetzdata' \
       -ldflags="-X github.com/apache/answer/cmd.Version=$ANSWER_VERSION" \
       -o /out/answer ./cmd/answer

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends bash ca-certificates curl dumb-init \
    && rm -rf /var/lib/apt/lists/*
COPY --from=backend /out/answer /usr/bin/answer
COPY i18n/ /data/i18n/
COPY script/entrypoint.sh /entrypoint.sh
RUN mkdir -p /data/uploads && chmod 755 /entrypoint.sh
EXPOSE 80
ENTRYPOINT ["/usr/bin/dumb-init", "--", "/entrypoint.sh"]
