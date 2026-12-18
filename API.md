# B00 API contracts

When onboarding is configured, the backend exposes the following routes on the frontend origin. The cookie-based session identifies the actor.

| Method | Path | Purpose |
|---|---|---|
| GET | /v1/auth/google | Start Google OIDC |
| GET | /v1/auth/google/callback | Verify the Google response and create a session |
| POST | /v1/auth/register | Email a single-use registration link |
| POST | /v1/auth/register/complete | Set a password with the verification token and create a session |
| POST | /v1/auth/login | Authenticate with email and password |
| POST | /v1/auth/logout | Delete the active session |
| GET | /v1/auth/session | Read the current user email and scoped organization summaries |
| POST | /v1/organizations | Create an organization owned by the authenticated account |

Organization creation accepts `name` and `requestId` (UUID). Retry the same operation with the same request ID. Cookie-bearing mutations require the configured Origin.

## Future protected administration routes

| Method | Path | Purpose |
|---|---|---|
| GET | /v1/me/organizations | List accessible organizations |
| GET | /v1/organizations/{organizationId} | Read organization profile |
| PATCH | /v1/organizations/{organizationId} | Update organization profile |
| POST | /v1/organizations/{organizationId}/workshops | Create a workshop |
| PATCH | /v1/organizations/{organizationId}/workshops/{workshopId} | Update workshop overrides |
| POST | /v1/organizations/{organizationId}/workshops/{workshopId}/archive | Archive a workshop |
| POST | /v1/organizations/{organizationId}/workshops/{workshopId}/restore | Restore a workshop |
| GET | /v1/organizations/{organizationId}/members | List organization membership |
| GET | /v1/organizations/{organizationId}/workshops/{workshopId}/members | List the scoped team |
| PUT, DELETE | /v1/organizations/{organizationId}/workshops/{workshopId}/members/{userId} | Assign or revoke a workshop role |
| DELETE | /v1/organizations/{organizationId}/members/{userId} | Revoke organization membership |

Use stable string IDs, an opaque `after` cursor and a maximum page size of 50. Lists return `items` and `nextCursor`. Workshop lists can request `historical=true` to see permitted archived summaries. Membership lists return user ID, display name, role and active status within the requested scope. Commercial profile updates accept named fields, including `name`, `legalName`, `taxId`, `email`, `phone`, `address` and `logo`. Invitations accept normalized email, organization role and scoped workshop assignments. A request ID identifies each individual mutation and retry within the authenticated scope.

Use machine-readable error codes in English. Map invalid input to 400, unauthenticated actors to 401, denied operations within a known scope to 403, missing and foreign resources to 404, and state conflicts to 409. Infrastructure errors return a generic server error. The caller never supplies the authenticated actor or verified recipient email in a request DTO.

## Registered invitation routes

Accounts with organization administration permissions can list, send and revoke invitations. The create request has `email`, `role`, `requestId` and `assignments` fields. A mail delivery failure returns 502 after persistence; retry with the same request ID to reuse the invitation. Invitations expire seven days after creation. Inspecting and accepting require a session whose verified email matches the recipient.

| Method | Path |
|---|---|
| GET | /v1/organizations/{organizationId}/workshops |
| GET | /v1/organizations/{organizationId}/workshops/{workshopId} |
| GET, POST | /v1/organizations/{organizationId}/invitations |
| GET | /v1/organizations/{organizationId}/invitations/{invitationId} |
| POST | /v1/organizations/{organizationId}/invitations/{invitationId}/accept |
| POST | /v1/organizations/{organizationId}/invitations/{invitationId}/revoke |

The frontend invitation link survives Google sign-in and email sign-up. The server restricts the continuation to the caller's MotRail origin and the invitation route. SMTP uses the existing onboarding configuration.

### Authenticated workspace entry

- `GET /v1/auth/session?after=<cursor>` returns the authenticated email, a page of accessible organizations and a `nextCursor`. An empty cursor ends pagination.
- `GET /v1/organizations/{organizationId}/workshops?after=<cursor>` lists active workshops and their effective roles. Organizations outside the caller's access return 404.
- `POST /v1/organizations/{organizationId}/workshops` accepts `name` and a UUID `requestId`. Organization owners and admins can create a workshop. Successful creation and safe retries return 201 with `id`. The API authorizes the operation and persists the workshop and audit event transactionally.

### Team directory and workshop assignments

- `GET /v1/organizations/{organizationId}/team?after=<cursor>` lists organization members for owners and admins.
- `GET /v1/organizations/{organizationId}/workshops/{workshopId}/team?after=<cursor>` lists members visible within that workshop. Managers can only access the scoped directory allowed by the workshop policy.
- Both list endpoints return `items` and `nextCursor`. Each item carries `id`, `name`, `organizationRole`, scoped `role`, and `active`.
- `POST /v1/organizations/{organizationId}/workshops/{workshopId}/team/{memberId}` accepts a UUID `requestId`, a workshop `role`, and a boolean `active`. It returns 204 after an authorized assignment or revocation. The use case rechecks organization membership, workshop scope and the requested role before writing.

The team display name uses the stored name where present and falls back to the account email within the authorized team directory.

### Personal and entity details

All routes require the authenticated cookie session. Writes use POST and retain the configured origin check.

- `GET /v1/account/profile` returns the signed-in user's name, email, phone, optional birth date, and sign-in method. `POST /v1/account/profile` accepts a partial update to `name`, `phone` and `birthDate`. Birth dates are ISO date-only strings. Send an empty string to clear the phone or birth date. Unknown fields are rejected.
- `POST /v1/account/password` accepts `currentPassword` and `newPassword` for email/password accounts. The new password follows the existing policy. Success returns 204 and a fresh session cookie. Earlier sessions are invalidated through an account credential version checked on each protected operation. Older session records default to version zero.
- `GET /v1/organizations/{organizationId}/details` and `GET /v1/organizations/{organizationId}/workshops/{workshopId}/details` return the allowed profile fields, effective role and `canEdit`. Use POST to the same path with a UUID `requestId` and a partial `profile`. Supported fields are `name`, `email`, `phone`, `address`, `complement`, `postalCode`, `municipality`, `province`, and `country`. Optional fields can be cleared with empty strings. Organization details require active organization membership, and workshop details require effective active workshop access. Organization updates require owner/admin. Workshop updates also allow the manager assigned to that workshop.
