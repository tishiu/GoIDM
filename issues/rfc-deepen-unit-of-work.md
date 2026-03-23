# RFC: Deepen Unit-Of-Work Transaction Boundary

## Problem
Transaction orchestration is repeated in logic modules and leaks persistence mechanics (`goqu.WithTx`, repository rebinding via `WithDatabase`).

Current hotspots include:
- `internal/logic/account.go`
- `internal/logic/download_task.go`
- `internal/dataaccess/database/*` with `WithDatabase` rebinding

## Why Current Design Is Shallow / Hard To Test
- Business methods directly manage transaction begin/commit scope.
- Repository transaction rebinding appears in use-case code.
- Transaction behavior is duplicated across modules.
- Hard to test orchestration behavior without touching persistence details.

## Proposed Module Boundary
Introduce one shared transaction boundary used by business modules.

```go
type UnitOfWork interface {
    Do(ctx context.Context, fn func(ctx context.Context, repos Repositories) error) error
}

type Repositories struct {
    Accounts       AccountRepository
    Passwords      AccountPasswordRepository
    DownloadTasks  DownloadTaskRepository
    TokenPublicKey TokenPublicKeyRepository
}
```

Business logic calls `uow.Do(...)`; transaction lifecycle and rebinding stay hidden.

## Dependency Strategy
Category: **Local-substitutable**.

Adapters:
- Production: `GoquUnitOfWork` uses real DB transaction and tx-scoped repositories.
- Tests: in-memory/fake UoW (with optional rollback simulation), or embedded DB integration UoW.

## Migration Plan
1. Add `UnitOfWork` interface and production implementation.
2. Add repository provider struct for tx-scoped repos.
3. Refactor `account` and `downloadTask` writes to use `uow.Do`.
4. Remove direct `WithTx` and `WithDatabase` usage from business methods.
5. Keep `WithDatabase` internal/private to adapter layer where possible.

## Test Plan
Boundary tests to add:
- On callback success, commit path is used.
- On callback error, rollback path is used.
- Multi-repository writes remain atomic.

Adapter contract tests:
- tx-scoped repository selection.
- lock behavior consistency inside transaction.

Old tests to delete:
- Any per-use-case transaction plumbing tests that become redundant with UoW boundary tests.

## Implementation Recommendations
- Keep UoW interface small; avoid generic service-locator growth.
- Keep repository handles typed (not string-keyed).
- Keep transaction policy centralized and reusable by all write-heavy modules.

## Open Questions
- Do we need read-only/isolation options now, or defer until required?
- How should nested UoW calls behave (join/no-op/error)?
