<!--
Licensed to the Apache Software Foundation (ASF) under one
or more contributor license agreements. See the NOTICE file
distributed with this work for additional information
regarding copyright ownership. The ASF licenses this file
to you under the Apache License, Version 2.0 (the
"License"); you may not use this file except in compliance
with the License. You may obtain a copy of the License at

  http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing,
software distributed under the License is distributed on an
"AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
KIND, either express or implied. See the License for the
specific language governing permissions and limitations
under the License.
-->

# User-bound MCP write tools

Answer's MCP server accepts user-owned personal access tokens (PATs) for
participation. It uses the same guarded REST operations in process, including
current permissions, reputation, visibility, CAPTCHA, duplicate-request
rejection, review, and version history. No remote HTTP hop or browser session
is created for a tool call.

## Configure

1. Enable personal access tokens under **Admin → Security**.
2. Enable MCP under **Admin → MCP**. Turn on **Allow MCP writes** to expose
   write tools. This switch defaults to off, including for existing
   installations that lack the setting.
3. The user creates a scoped, expiring PAT in **Settings → Personal access
   tokens** and configures the MCP client with the server's Streamable HTTP URL and header:

```text
URL: https://answer.example.com/answer/api/v1/mcp
Authorization: Bearer answer_pat_…
```

For legacy SSE clients, use `/answer/api/v1/mcp/sse` and attach the credential to both the SSE connection and its message requests.
A session is bound to the credential that opened it; reconnect when replacing
that credential. Every tool invocation checks current credential, account,
instance, scope, and tool policy. Revocation, expiry, suspension, or disabling
PAT/MCP access therefore also blocks calls on an already-open connection.
Turning off **Allow MCP writes** hides write tools from discovery and blocks
write calls on existing connections. Read tools remain available.

Existing `read-only` and `global` instance API keys can call read tools,
including JSON-RPC reads sent through POST. Neither key kind grants a user
identity or permits MCP writes. The PAT toggle affects PAT credentials;
the MCP toggle affects all MCP credentials.

## Tools and scopes

| Tool | Required scope | Inputs |
| --- | --- | --- |
| `ask_question` | `question.create` | `title`, Markdown `content`, string-array `tags`, optional `dry_run`, `allow_duplicate` |
| `post_answer` | `answer.create` | `question_id`, Markdown `content`, optional `dry_run` |
| `add_comment` | `comment.create` | `object_id`, `content`, optional `reply_to_comment_id` |
| `vote_up` / `vote_down` | `vote.write` | `object_id`, `object_type` (`question`/`answer`), optional `is_cancel` |
| `get_reactions` | `reaction.read` | `object_id` |
| `add_or_remove_reaction` | `reaction.write` | `object_id`, `object_type`, `emoji`, `action` (`activate`/`deactivate`) |
| `update_question` | `question.update` | own question `id`, `title` and/or `content`, optional `edit_summary` |
| `update_answer` | `answer.update` | own answer `id`, `content`, optional `edit_summary` |
| `accept_answer` | `answer.accept` | own `question_id`, `answer_id` |

PAT permissions apply across transports. For example, `question.read`
authorizes REST question reads and MCP `get_questions` / `get_question_detail`;
`question.create` authorizes REST question creation and MCP `ask_question`;
`question.update` authorizes question edits through either transport. Once
**Allow MCP writes** is enabled, a PAT with an existing write scope can use
its matching MCP write tool. The switch only applies to MCP. REST continues
to use the PAT's existing scopes.

Scopes do not imply one another. Existing create/vote scopes gain no edit,
comment, reaction, or acceptance authority. Account permissions continue to
apply even when a token has every scope. Own-only MCP edits and question-author
acceptance apply even to an administrator's PAT.

For PAT-authenticated read tools, `get_questions` and `get_question_detail`
require `question.read`, `get_answers_by_question_id` requires `answer.read`,
`get_comments` requires `comment.read`, and `get_user` requires `user.read`
(also used by the REST public-profile endpoint). Tag tools accept
`question.read` or `question.create`. Semantic search returns questions,
answers, and nested comments, so it requires all three read scopes and remains
conditional on existing embedding support. Existing read tools retain their
public-content behavior. Question search is constrained to questions even when
input includes answer-search operators.

`tools/list` exposes the available tools allowed by the caller's PAT scopes
and credential kind. Invocation-time checks remain authoritative if a client
retains an older tool list. The instance MCP enable switch controls the whole
transport; it does not change the token's REST permissions.

## Results and duplicate handling

Participation results include `id`, `url`, `moderation_status`, and underlying
action `data`. Publication states include `published`, `pending`, and
`rejected`; non-publication state changes return `applied`. Inputs are mapped
to the existing content schemas; callers cannot supply a user ID, role, or
internal permission flags. An explicit `object_type` must match the object.

`get_reactions` returns available identifiers (`heart`, `smile`, `frown`) and
the target's current reaction summary.

`ask_question` recommends searching first and also queries the existing
visibility-aware similarity operation. A title-word similarity of at least
80% returns `created: false`, `moderation_status: duplicate_found`, and existing
question IDs/links. The caller can explicitly use `allow_duplicate: true` to
proceed. Normal duplicate-request/rate-limit protections still apply.

Edits preserve omitted question title/content and existing tags, and create
normal revision history. Acceptance preserves the existing acceptance and
self-answer restrictions.

## Dry runs

For `ask_question` and `post_answer`, `dry_run: true` runs the shared payload,
permission, target, tag, answer-limit, and CAPTCHA-policy checks without
creating content/tags, activity, review records, revisions, or notifications.
It reports `valid`, `requires_captcha`, `would_create_tags`, a moderation
assessment, and question duplicate candidates.

A reviewer can implement the optional `plugin.ReviewerPreviewer` interface
for side-effect-free `PreviewReview` decisions. The preview reports each
reviewer's rule/reason and preserves the normal first-decision ordering.
Legacy reviewers are not invoked by a preview; their assessment is explicitly
`unknown` with reason `reviewer_does_not_support_side_effect_free_preview`.
A preview never promises that later publication will succeed under changed
state or policy. Actual writes always revalidate through the normal path.

Tool errors use `isError: true` with structured `error.http_status`,
`error.server_reason`, `error.message`, and `error.data` where available.
CAPTCHA and moderation decisions are surfaced to the caller; the server does
not bypass or solve a challenge for an agent.

Deletion, closing/reopening, account/site/plugin administration, and bulk
operations are not MCP tools.
