# RFC: Enforce Domain/Adapter Type Ownership

## Problem
Core logic and handlers depend on adapter-owned types (`database.*`, `producer.*`, protobuf transport types), causing schema changes to ripple through business code.

Current hotspots include:
- `internal/logic/download_task.go`
- `internal/logic/account.go`
- `internal/handler/consumer/consumer.go`
- `internal/dataaccess/database/download_task.go`

## Why Current Design Is Shallow / Hard To Test
- Business logic is coupled to DB row models and MQ event payload structs.
- Adapter and domain concerns are mixed, increasing seam risk.
- Tests become brittle because fixtures use adapter-specific types.

## Proposed Module Boundary
Define domain-owned models/repository contracts in core modules and move all mapping to adapters.

```go
type DownloadTask struct {
    ID        uint64
    AccountID uint64
    Type      DownloadType
    URL       string
    Status    DownloadStatus
    Metadata  map[string]any
}

type DownloadTaskRepository interface {
    Create(ctx context.Context, task DownloadTask) (uint64, error)
    Get(ctx context.Context, id uint64) (DownloadTask, error)
    ListByAccount(ctx context.Context, accountID uint64, q ListQuery) ([]DownloadTask, error)
    Update(ctx context.Context, task DownloadTask) error
    Delete(ctx context.Context, id uint64) error
}

type DownloadTaskEventPublisher interface {
    PublishCreated(ctx context.Context, event DownloadTaskCreated) error
}
```

Adapters own conversion:
- domain <-> database rows
- domain <-> MQ payloads
- domain <-> protobuf request/response

## Dependency Strategy
Category: **In-process**.

No new remote boundary is needed. This is ownership correction:
- domain types in logic/core
- adapter DTOs in dataaccess/handler adapter packages only

## Migration Plan
1. Introduce domain models and repository interfaces in core package.
2. Add mapping functions in DB/MQ/transport adapters.
3. Refactor logic methods to use domain models only.
4. Refactor handlers/consumers to map transport payloads to domain commands/events.
5. Remove direct `database.*` and `producer.*` imports from logic packages.

## Test Plan
Boundary tests to add:
- business behavior tests using domain models only.
- event handling tests via domain event contracts.

Adapter contract tests:
- DB mapper correctness (status/enums/metadata).
- MQ payload mapper correctness and backwards compatibility expectations.
- transport mapper correctness for gRPC models.

Old tests to delete:
- tests asserting business behavior with adapter structs once domain boundary tests exist.

## Implementation Recommendations
- Treat mapping code as adapter responsibility, not core logic responsibility.
- Keep core interfaces stable and domain-focused.
- Keep protobuf/database/event schema changes isolated to adapter layer.

## Open Questions
- Where should shared enum conversions live to avoid duplicated mappers?
- Do we version MQ payloads now or defer until first incompatible event change?
