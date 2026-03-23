# Architecture Deepening Plan

## Tasks
- [x] Explore codebase and identify deep-module candidates
- [x] Present candidates and capture selection (all 5)
- [x] Frame problem constraints for each selected candidate
- [x] Generate 3+ radically different interface designs (parallel)
- [x] Compare designs and recommend one per candidate
- [x] Write RFC issue files for each selected candidate
- [x] Add review notes and verification summary

## Notes
- Selection: all candidates (download workflow, account identity, UoW boundary, token lifecycle, domain/adapters ownership)

## Review
### Recommendation Summary
- Download workflow: use a ports-and-adapters workflow boundary with explicit caller methods and hidden state machine.
- Account identity: use minimal `Register/Login` aggregate boundary backed by injected policy ports.
- UoW: standardize on `UnitOfWork.Do(...)` to remove transaction plumbing from business logic.
- Token lifecycle: keep caller API minimal (`Issue/Verify`), hide key store/cache/clock/keyring.
- Type ownership cleanup: domain types in core, mapping code in adapters only.

### Verification
- Collected 4 parallel interface-design variants (minimal, flexible, common-caller, ports/adapters) and synthesized recommendations.
- Generated 5 implementation-ready local RFC files in `issues/` with problem, interface, dependency strategy, migration, test plan, and open questions.

## Implementation
### Completed
- Implemented identity boundary methods (`Register`, `Login`) while preserving backward-compatible wrappers.
- Implemented workflow boundary methods for download tasks (`CreateTask`, `ListTasks`, `UpdateTask`, `DeleteTask`, `FetchFile`, `ExecutePending`, `ExecuteTask`, `ResetStuckTasks`) plus compatibility wrappers.
- Added shared `UnitOfWork` abstraction and migrated account/download write transactions onto `UnitOfWork.Do(...)`.
- Added token boundary methods (`Issue`, `Verify`) while retaining previous methods for compatibility.
- Removed download-created event struct leakage from logic by changing producer API to publish by task ID.
- Updated gRPC/consumer/jobs layers to call boundary methods directly.
- Fixed scheduler wiring bug for stale-task reset job.
- Fixed MQ consumer shutdown loop bug.
- Fixed two DB accessor bugs in download-task query/reset logic.

### Verification
- Ran `go fmt ./internal/logic ./internal/handler/... ./internal/dataaccess/... ./internal/app`.
- Ran `go test ./...` with successful compile across all packages.
