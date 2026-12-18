# MotRail backend working agreements

Use [MotRail Project Brain](https://github.com/JoseMa39/motrail-project-brain) as the authoritative shared project record. In the local workspace it is available at `../motrail-project-brain`.

Follow its [AGENTS.md](https://github.com/JoseMa39/motrail-project-brain/blob/main/AGENTS.md) before and after each material iteration, and start with its [CURRENT.md](https://github.com/JoseMa39/motrail-project-brain/blob/main/CURRENT.md) for the active handoff. Keep backend implementation and test evidence in this repository and link it from the relevant Project Brain record.

## Backend architecture

- Preserve layer-first Clean Architecture. The only direct subdirectories of `internal/` are `domain/`, `usecases/`, and `infrastructure/`.
- Keep domain rules in `internal/domain` and workflow orchestration in `internal/usecases`. Place outbound adapters such as MongoDB and external service clients in `internal/infrastructure`. Keep inbound HTTP controllers, routing, server lifecycle, and composition under `cmd/api`.
- Keep `cmd/api` as the single executable entry point. Check schema compatibility at startup and use the schema subcommand of the same executable for explicit schema updates.
- Keep organization and workshop authorization at the backend boundary for each operation. Resolve grants from active memberships in `users.organizations` under the approved Project Brain policy.

## Go code quality

- Optimize for a human reading and maintaining the code. Use descriptive English names, cohesive packages and functions, and explicit control flow. Return early on errors and keep the successful path readable. Explain intent and invariants in comments when the code alone cannot express them.
- Use [Effective Go](https://go.dev/doc/effective_go) and [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments) as references. Prefer standard-library idioms and existing project conventions. Pass context explicitly where needed and preserve error causes when wrapping adds useful context.
- Apply SOLID where it clarifies responsibilities and dependency direction. Prefer composition and concrete types by default. Keep interfaces small and define them where they are consumed when a dependency boundary needs one.
- Review established patterns when a design problem warrants it. Adopt a pattern when it makes responsibilities, testing, or extension clearer. Avoid speculative abstractions, unnecessary wrappers, and generic packages without a clear responsibility.
- Run `gofmt` on modified Go files, `go vet ./...`, and relevant tests for code changes. Use integration tests for affected persistence and authorization paths when available. Report checks that could not be run.
