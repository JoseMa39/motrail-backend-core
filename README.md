# MotRail backend core

B00 establishes organization and workshop access in a Go modular monolith. Go use cases own authorization, MongoDB implements the persistence ports, and Gin exposes liveness and readiness. Production identity integration is tracked separately in [Project Brain](https://github.com/JoseMa39/motrail-project-brain/blob/main/features/B00.md).

## Docker and MongoDB Atlas

Copy `.env.example` to `.env.local` if the local file is missing. Set `MOTRAIL_MONGODB_URI` to the complete Atlas driver URI, inside single quotes, and set `MOTRAIL_MONGODB_DATABASE` to the application database name. Use the database user's credentials in the URI and percent-encode reserved characters in those credentials. Atlas must allow the client network to connect. [Atlas connection troubleshooting](https://www.mongodb.com/docs/atlas/troubleshoot-connection/)

With Docker running, build the image, apply the schema to the configured database, and start the API:

```sh
docker compose build api
docker compose run --rm api schema
docker compose up -d api
curl --fail http://127.0.0.1:8080/health/ready
```

The API checks the schema version at startup and on readiness probes. Run the schema subcommand when initializing the database or applying schema changes.

## Verification

Go 1.25 or later and MongoDB running as a replica set are required for database integration tests. Use an isolated test server. The integration test creates and drops its own database.

```sh
go vet ./...
go test ./...
MOTRAIL_TEST_MONGODB_URI='mongodb://127.0.0.1:27017/?replicaSet=rs0' go test -race -count=1 ./...
```

Set `MOTRAIL_MONGODB_URI` and `MOTRAIL_MONGODB_DATABASE` for schema setup and runtime. Run `go run ./cmd/api schema` with a database role allowed to create collections, configure validators, and create indexes. The API defaults to `127.0.0.1:8080`; override this with `MOTRAIL_HTTP_ADDRESS`. Run the API with `go run ./cmd/api` when needed.

## Access and persistence

- Global users embed organization memberships and per-workshop assignments. The organization’s owner reference grants owner access. Organization and workshop commercial profiles are canonical in their respective collections.
- Scoped use cases resolve roles against current membership and workshop state. Repository transactions use a shared organization write to serialize access changes, invitation acceptance, and the last-active-workshop invariant. Cross-organization changes to the same user use a versioned write.
- Schema setup installs version 1 validators and indexes. User email, application IDs and pending invitation recipient pairs have unique indexes. Nested membership pairs are validated within each user document. Each membership array is capped at 100 entries.
- Access changes and their audit records are written in one transaction. Audit records retain actor ID after revocation. An invite for a verified global user must match that user’s stored email. New invitees can be created from the trusted principal during acceptance.

## HTTP surface

Active routes are `GET /health/live` and `GET /health/ready`. Readiness checks MongoDB and the installed schema version. Protected contracts are documented in [API.md](API.md).
