# Fork Dev Release Recovery

## Trigger Contract

The fork publishes from `fjiangming/sub2api` on `dev` through
`.github/workflows/custom-dev-release.yml`. Its existing `push` event builds
ordinary dev updates; `workflow_dispatch` is a separate manual event.
An up-to-date push creates no new event. Pushes changing only
`CUSTOMIZATIONS.md` and `CONVERSATION_LOGS.md` are intentionally excluded from
the fork release workflow. Neither a successful manual dispatch nor a
documentation-only excluded push proves automatic publication.

Keep the repository/ref checks, read-only default token permissions, backend
lint/unit/race/vulnerability checks, frontend build, five updater archives,
native amd64/arm64 runtime checks and serialized highest-version promotion.
Source publication does not deploy a running server.

## Observed Incident

On 2026-12-01 the repository permissions API returned `enabled: true` and the
release workflow returned `active`, but attempts to dispatch the verified dev
revision returned HTTP 422:

```text
Actions has been disabled for this repository.
```

No workflow run was created for that source. Reapplying the same enabled
repository policy and enabling the individual workflow did not remove the
rejection. GitHub did not expose the internal reason for the inconsistent
execution state; do not claim that the user disabled it, billing was exhausted,
or code compilation failed without evidence.

Upstream version-sync commits contained skip markers, but the previously
successful 0.2.24 merge contained the same kind of commits. They alone do not
establish this incident's cause. The default branch also lacked the custom
release workflow; manual UI discovery and push-triggered execution must be
diagnosed separately rather than changing the default branch as a workaround.

## Recovery And Acceptance

After confirming there were no active builds, the user disabled Actions in the
repository's Actions permissions UI, saved, restored the original enabled
policy and saved again. The subsequent manual request was accepted with
HTTP 204 and created run `46641550381` for dev source
`1cc0293a18e2e499645c410715d5df968b79ec29`.

Verify automatic recovery with an ordinary, meaningful dev commit, such as this
incident runbook, without a skip instruction. Preserve unrelated working
changes and do not rewrite branch history. Require the CI, Security Scan and
Fork Dev Release runs to report `event: push` and the exact pushed head SHA.
Cancel only a known superseded run created by this maintenance task once the
replacement release has started; do not cancel another operator's builds.

Wait for the existing release gates. Verify the published release tag resolves
to the tested source, the five archive digests match `checksums.txt`, and the
versioned image plus promoted `dev`/`latest` aliases agree with both architecture
revision labels. Keep hosted-check failures visible; do not weaken checks to
obtain a release. If execution is rejected again despite enabled settings,
retain the error and GitHub request ID and inspect the repository UI or contact
GitHub support rather than repeatedly changing source or credentials.
