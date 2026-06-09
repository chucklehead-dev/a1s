# Device Auth Screen

Code: `cmd/a1s/screen_deviceauth.go`

`deviceAuthScreen` is the legacy full-screen SSO OIDC device authorization
surface. Direct SSO registration management now happens in the credentials table
registration modal, which shows the verification URL and waiting spinner inline.
This screen remains as a root-model device-auth helper path.

## Ownership

- Stores the verification URI and polling parameters for the active device auth
  flow.
- Handles `deviceAuthStartedMsg`, `authPollMsg`, `authCompleteMsg`, and
  `authTimeoutMsg`.
- Uses root-model helpers to persist credentials and return to the credentials
  table.

## Boundaries

The screen does not construct SSO clients itself. It reads the active client from
the root model and writes results through root-model credential helpers so token
storage stays in the same path as other credential mutations.

## Tests

Use screen/scope tests around SSO registration authorization and cancellation
when changing this flow. Device-auth polling is intentionally not guarded by
generation; only this screen rearms polling.
