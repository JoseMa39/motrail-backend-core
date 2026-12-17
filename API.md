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
| GET, POST | /v1/organizations/{organizationId}/workshops | List accessible workshops or create a workshop |
| GET, PATCH | /v1/organizations/{organizationId}/workshops/{workshopId} | Read effective profile or update workshop overrides |
| POST | /v1/organizations/{organizationId}/workshops/{workshopId}/archive | Archive a workshop |
| POST | /v1/organizations/{organizationId}/workshops/{workshopId}/restore | Restore a workshop |
| GET | /v1/organizations/{organizationId}/members | List organization membership |
| GET | /v1/organizations/{organizationId}/workshops/{workshopId}/members | List the scoped team |
| PUT, DELETE | /v1/organizations/{organizationId}/workshops/{workshopId}/members/{userId} | Assign or revoke a workshop role |
| DELETE | /v1/organizations/{organizationId}/members/{userId} | Revoke organization membership |
| GET, POST | /v1/organizations/{organizationId}/invitations | List or create invitations |
| DELETE | /v1/organizations/{organizationId}/invitations/{invitationId} | Revoke a pending invitation |
| POST | /v1/organizations/{organizationId}/invitations/{invitationId}/accept | Accept as the verified recipient |

Use stable string IDs, an opaque `after` cursor and a maximum page size of 50. Lists return `items` and `nextCursor`. Workshop lists can request `historical=true` to see permitted archived summaries. Membership lists return user ID, display name, role and active status within the requested scope. Commercial profile updates accept named fields, including `name`, `legalName`, `taxId`, `email`, `phone`, `address` and `logo`. Invitations accept normalized email, organization role and scoped workshop assignments. A request ID identifies each individual mutation and retry within the authenticated scope.

Use machine-readable error codes in English. Map invalid input to 400, unauthenticated actors to 401, denied operations within a known scope to 403, missing and foreign resources to 404, and state conflicts to 409. Infrastructure errors return a generic server error. The caller never supplies the authenticated actor or verified recipient email in a request DTO.
