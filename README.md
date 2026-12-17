# MotRail backend core

B00 establishes organization and workshop access in a Go modular monolith. Go use cases own authorization, MongoDB implements the persistence ports, and Gin exposes liveness and readiness. Production identity integration is tracked separately in [Project Brain](https://github.com/JoseMa39/motrail-project-brain/blob/main/features/B00.md).

## Verification

Go 1.25 or later and MongoDB running as a replica set are required for database integration tests. Use an isolated test server. The integration test creates and drops its own database.

```sh
go vet ./...
go test ./...
MOTRAIL_TEST_MONGODB_URI='mongodb://127.0.0.1:27017/?replicaSet=rs0' go test -race -count=1 ./...
```

Set `MOTRAIL_MONGODB_URI` and `MOTRAIL_MONGODB_DATABASE` for schema setup and runtime. Run `go run ./cmd/schema` with a database role allowed to create collections, configure validators, and create indexes. The API defaults to `127.0.0.1:8080`; override this with `MOTRAIL_HTTP_ADDRESS`. Run the API with `go run ./cmd/api` when needed.

An operator with database write access can run the following command after the verified global identity has been registered. B00 has no public user enrollment route.

```sh
go run ./cmd/provision -request-id REQUEST_ID -organization-id ORGANIZATION_ID -owner-id VERIFIED_USER_ID -name 'Workshop group'
```

Reuse the same request ID only to retry the same operation. Use a new request ID for changed inputs. The command records operator provisioning in the audit collection.

## Access and persistence

- Global users embed organization memberships and per-workshop assignments. The organization’s owner reference grants owner access. Organization and workshop commercial profiles are canonical in their respective collections.
- Scoped use cases resolve roles against current membership and workshop state. Repository transactions use a shared organization write to serialize access changes, invitation acceptance, and the last-active-workshop invariant. Cross-organization changes to the same user use a versioned write.
- Schema setup installs version 1 validators and indexes. User email, application IDs and pending invitation recipient pairs have unique indexes. Nested membership pairs are validated within each user document. Each membership array is capped at 100 entries.
- Access changes and their audit records are written in one transaction. Audit records retain actor ID after revocation. An invite for a verified global user must match that user’s stored email. New invitees can be created from the trusted principal during acceptance.

## HTTP surface

Active routes are `GET /health/live` and `GET /health/ready`. Readiness checks MongoDB and the installed schema version. Protected contracts are documented in [API.md](API.md).
