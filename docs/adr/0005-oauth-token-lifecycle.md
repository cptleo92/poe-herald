# 0005. GGG OAuth token lifecycle

- Status: Accepted (not yet implemented). Token refresh is blocked until GGG enables the refresh grant.
- Date: 2026-12-03

## Context

Users link their GGG account with OAuth. Poe Herald is a confidential client. According to [GGG's authorization docs](https://www.pathofexile.com/developer/docs/authorization):

- **Access tokens** last 28 days. Trust the `expires_in` value in the token response: the docs' own example shows 30 days.
- **Refresh tokens are available only if GGG enables the refresh grant for the application:** "If your application has access to the refresh token grant type then you will receive an additional `refresh_token` property."
- **When enabled, refresh tokens** last 90 days from the original link. A refresh returns a new refresh token with the same expiry ("You cannot extend the expiration time of your refresh token in any way"). The used refresh token expires immediately. The response has no refresh-expiry field.
- **A user can revoke access** at any time from their GGG profile.

Poe Herald's GGG application lists only `authorization_code` under "Available Grants". The token response has no `refresh_token`, so the stored `users.oauth_refresh_token` is an empty string. **A link therefore dies when the access token expires, about 28 days after the user links.** After that, every GGG call for the user fails with 401, and the daily leaderboard skips the user without any visible sign.

Changes to an application's OAuth details go through `oauth@grindinggear.com`. GGG's developer docs also say that they are "currently unable to process new applications". A request to add the refresh grant may take a long time or may never be answered.

## Decision

**1. Ask GGG for the refresh grant.** Email `oauth@grindinggear.com` and ask for `refresh_token` to be added to the application's available grants.

**2. Design for the 28-day link now.** The reminder and fallback below work without refresh tokens. They use `oauth_expires_at` as the time the link dies.

- **Send one reminder DM, 3 days before the link dies.** A daily job in the existing cron runner finds users where `oauth_expires_at` is less than 3 days away and `relink_reminded_at IS NULL`. It DMs each user and asks them to run `/link-account` again, then sets `relink_reminded_at`. The column `users.relink_reminded_at TIMESTAMPTZ NULL` is cleared on re-link, so the reminder is sent once per link.
- **Fall back to the next command.** A DM can fail: users can block DMs from server members (Discord error `50007`), and a bot can DM a user only while they share a server. When a GGG call returns 401, the bot treats the link as dead. Slash commands answer with an ephemeral message that asks the user to run `/link-account` again. The daily leaderboard skips the user.
- **Store expiry as an instant.** Migrate `users.oauth_expires_at` from `TIMESTAMP` to `TIMESTAMPTZ`, in the same migration that adds `relink_reminded_at`. It is an instant, not a wall-clock reading, and the other tables already use `TIMESTAMPTZ`. Existing values were written in UTC, so the migration uses `USING oauth_expires_at AT TIME ZONE 'UTC'`.

**3. When GGG enables refresh, refresh lazily, before use.** This part is blocked until then.

- A `validToken(user)` helper runs before every GGG API call. If `oauth_expires_at` is less than 1 day away, it exchanges the refresh token (`grant_type=refresh_token`), saves the new access token, refresh token, and `oauth_expires_at`, and returns the new access token.
- One global mutex serializes refreshes. Each refresh makes the old refresh token invalid, so two refreshes for the same user at the same time would race, and the loser would get a false "relink required" result.
- Add `users.refresh_expires_at TIMESTAMPTZ`, set to link time + 90 days on every link. The reminder then uses `refresh_expires_at` instead of `oauth_expires_at`.
- A refresh that fails with `invalid_grant` (expired or revoked) marks the link as dead, and the same fallback applies.

## Alternatives considered

**Refresh strategy** (for when the grant is available)

- **A daily cron that refreshes tokens close to expiry.** This keeps all refresh logic in one place. It refreshes tokens that may never be used, and if the cron fails for a few days, tokens expire. The leaderboard cron already touches every linked user each day, so lazy refresh keeps their tokens current anyway.
- **Refresh on 401, then retry.** No expiry math. A 401 also means "access revoked", so the two cases must be told apart, and each failure costs an extra request against GGG's tight rate limits.
- **`golang.org/x/oauth2` TokenSource.** This is the standard Go library. It still needs a custom wrapper to save rotated tokens, which is most of the work, and the existing code exchanges tokens by hand. Using the library would mean two styles in one codebase.

**Re-link notification**

- **No reminder; only the ephemeral error on the next command.** This was chosen at first, because a DM seemed like noise and other PoE tools do not send one. It was rejected because those tools are mostly websites, where an expired login appears as a normal "log in again" screen on the next visit. This bot's leaderboard runs without the user, so with no reminder, a user with an expired link drops off the board and nobody tells them why. Without refresh tokens, links die every 28 days, which makes a reminder more useful, not less.
- **A 7-day lead time.** This is common when links last 90 days. Rejected because GGG may never enable the refresh grant (a past request took about a month to get an answer). With 28-day links, a 7-day reminder arrives only 3 weeks after each link, which feels like noise. 3 days is still enough warning for a user who plays regularly.
- **Two DMs (7 days before and on the day of expiry).** This is the industry pattern (several reminders through email and an in-app banner). It needs more tracking and makes more noise, and the next-command fallback already covers a missed DM.

## Consequences

- **Without the refresh grant:** users link again about every 28 days, with a reminder about 25 days after each link. That is the largest usability cost in the bot, and it depends on GGG.
- **With the refresh grant:** users link again every 90 days.
- **Silent fallback:** a user who blocks DMs does not get the reminder. They find out the next time they run a command.
- **Helper discipline (after refresh ships):** every GGG call path must go through `validToken`.
- **Serialized refreshes:** all refreshes share one lock. This is fine at this scale. At a larger scale, use one lock per user or `SELECT ... FOR UPDATE`.
- **Revisit:** if GGG refuses the refresh grant, check whether a reminder DM about every 4 weeks is too much noise.
