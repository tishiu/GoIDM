# RFC: Deepen Download Workflow Module

## Problem
The download task behavior is spread across multiple concerns in one surface area: auth/token parsing, ownership checks, database writes and row locking, queue publication, HTTP download execution, file persistence, and metadata handling.

Current hotspots include:
- `internal/logic/download_task.go`
- `internal/logic/downloader.go`
- `internal/dataaccess/mq/producer/download_task_created.go`
- `internal/dataaccess/file/client.go`
- `internal/handler/consumer/consumer.go`

This coupling makes behavior hard to test at the boundary because correctness currently depends on interaction between several adapters and state transitions.

## Why Current Design Is Shallow / Hard To Test
- Business state machine and adapter choreography are mixed in one class.
- Transaction semantics (`WithTx`, row locks, update ordering) leak into use-case code.
- Queue/file/network side effects are not hidden behind one workflow contract.
- There are no current boundary tests for `create -> execute -> file fetch` lifecycle.

## Proposed Module Boundary
Adopt one deep workflow boundary with explicit read/write split and internalized orchestration.

```go
type DownloadWorkflow interface {
    CreateTask(ctx context.Context, token string, cmd CreateDownloadTaskCmd) (*DownloadTaskView, error)
    ListTasks(ctx context.Context, token string, q ListDownloadTasksQuery) (DownloadTaskPage, error)
    UpdateTask(ctx context.Context, token string, cmd UpdateDownloadTaskCmd) (*DownloadTaskView, error)
    DeleteTask(ctx context.Context, token string, id uint64) error
    FetchFile(ctx context.Context, token string, id uint64) (io.ReadCloser, error)
    ExecuteTask(ctx context.Context, id uint64) error
    ExecutePending(ctx context.Context) error
}
```

Callers (gRPC, MQ consumer, cron jobs) use this interface only. The module hides:
- token-to-principal resolution
- task ownership checks
- status transitions (`pending -> downloading -> success/failed`)
- event publish policy
- downloader and file store selection

## Dependency Strategy
Category: **Ports & Adapters** (remote/owned and I/O heavy boundary).

Ports owned by workflow module:
- `TaskStore`
- `TokenVerifier`
- `TaskEventPublisher`
- `DownloaderFactory`
- `BlobStore`
- `UnitOfWork`

Adapters:
- Production: MySQL/goqu repos, Kafka/Sarama publisher, HTTP downloader, Local/S3 file store.
- Tests: in-memory task store, fake token verifier, fake event bus, stub downloader, in-memory blob store.

## Migration Plan
1. Introduce domain-centric `DownloadTask` model and workflow ports without changing handlers.
2. Implement workflow service that wraps existing behavior from `logic/download_task.go`.
3. Move MQ consumer and cron jobs to call workflow methods only.
4. Move gRPC handler methods to workflow boundary and remove direct adapter leakage.
5. Delete/reduce old orchestration methods once all callers are migrated.

## Test Plan
Boundary tests to add:
- Create task publishes event and stores pending state.
- Execute task transitions state correctly for success and failure paths.
- Execute pending respects concurrency policy and idempotency.
- Fetch file enforces ownership and success-status preconditions.
- Unsupported download type marks task failed without panic.

Adapter contract tests:
- DB repository mapping for status/metadata and lock semantics.
- MQ event serialization/deserialization.
- File store read/write contract for local and S3.

Old tests to delete:
- Any future shallow tests that only assert internal helper behavior in orchestration methods.

## Implementation Recommendations
- Keep state transitions inside workflow; adapters should never know workflow policy.
- Keep handlers/consumers/jobs as thin transport adapters.
- Use boundary DTOs/domain types, not `database.*` or `producer.*` types in workflow API.
- Reuse shared `UnitOfWork` abstraction for write operations.

## Open Questions
- Should event publication remain in-transaction outbox style or immediate publish after commit?
- Do we need download retry/backoff policy in the first refactor or as follow-up?
- Should `ExecutePending` own concurrency config or receive it from caller?
