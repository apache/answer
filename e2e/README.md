<!--
Licensed to the Apache Software Foundation (ASF) under one
or more contributor license agreements.  See the NOTICE file
distributed with this work for additional information
regarding copyright ownership.  The ASF licenses this file
to you under the Apache License, Version 2.0 (the
"License"); you may not use this file except in compliance
with the License.  You may obtain a copy of the License at
#
  http://www.apache.org/licenses/LICENSE-2.0
#
Unless required by applicable law or agreed to in writing,
software distributed under the License is distributed on an
"AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
KIND, either express or implied.  See the License for the
specific language governing permissions and limitations
under the License.
-->

# End-to-end tests

This suite builds the current checkout, installs Answer through its browser wizard,
and exercises the real HTTP server and database with Chromium. It does not mock
APIs, seed database tables, or use a released Answer image. External browser
requests, such as Gravatar images, are blocked so the journeys do not depend on
third-party service availability.

## Run

Install Docker Engine with Compose v2 (Docker Desktop on macOS also works), then
run from the repository root:

```sh
make e2e
# Or select a single backend:
make e2e DB=sqlite3
make e2e DB=mysql
make e2e DB=postgres
```

The equivalent entry point is `./e2e/run.sh [all|sqlite3|mysql|postgres]`.
The default runs all three backends sequentially. CI runs them as separate jobs.
The first run downloads the build tools, database and browser images. It requires
internet access and several GB of disk space. Go, Node.js, pnpm and browsers do
not need to be installed on the host.

Every backend gets a separate Compose project, network and fresh named volumes.
No ports are published to the host. The app and database are reachable only
inside the test network. The fixed credentials in the suite are disposable test
credentials, not deployment defaults. The runner removes only its own containers,
network and volumes on completion or failure; it does not prune other projects.
Do not run these destructive installation journeys against an existing site.

## Coverage

- All installation wizard steps, including required-field validation, config
  creation, schema initialization and the transition to the running application.
- Admin login and saving/reloading registration and email-verification settings.
- Tag creation, email registration, and login from fresh browser contexts.
- Posting, retrieving and editing a tagged question.
- Posting an answer as a different user, voting as an eligible third party,
  commenting and accepting the answer.
- Reloading pages to check that edits, votes, comments and acceptance persist.
- Finding content as an anonymous visitor through search and tag pages.
- Disabling registration and checking the setting from a new anonymous context.

Email verification is disabled **through the admin UI** in this isolated site so
registration does not require an external SMTP server. Email delivery, third-party
login providers and plugins are outside this suite.

The journeys are intentionally serial, use a single worker and do not retry:
installation must run once on empty state, and later journeys use its accounts
and content. A failed prerequisite stops that backend's later tests. Rerun the
runner, rather than an individual test against partially installed state.

## Results and debugging

Reports are written to `e2e/artifacts/<backend>/run.<id>/`:

- `test-results/results.xml`: JUnit results.
- `playwright-report/`: HTML report.
- `test-results/`: screenshots, video and traces retained for failed tests.
- `containers.log`: application and database logs.

Set `E2E_OUTPUT_DIR` to choose another output directory. CI uploads each backend's
artifacts even when a test fails. Reports can contain test-account credentials
and content; do not use real accounts or secrets in this suite.

To inspect a trace with a matching Playwright version:

```sh
cd e2e
npm ci
npx playwright show-trace artifacts/sqlite3/run.<id>/test-results/<failed-test>/trace.zip
```

`npm run check` type-checks the JavaScript config/tests, and `npm run test:list`
checks discovery without starting Answer. The browser package version and runner
image version must be updated together.
