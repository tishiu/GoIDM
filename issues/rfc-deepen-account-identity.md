# RFC: Deepen Account Identity Module

## Problem
Account registration and login behavior currently coordinates cache fallback, database writes, password hashing, and token issuance directly in `internal/logic/account.go`. This makes policy and persistence concerns tightly coupled.

Current hotspots include:
- `internal/logic/account.go`
- `internal/dataaccess/database/account.go`
- `internal/dataaccess/database/account_password.go`
- `internal/dataaccess/cache/take_account_name.go`
- `internal/logic/token.go`

## Why Current Design Is Shallow / Hard To Test
- Registration uniqueness policy is split across cache and DB access paths.
- Account and password writes are transaction-coupled in business code.
- Hashing and token concerns are mixed with account orchestration.
- No single boundary test exists for register/login behavior.

## Proposed Module Boundary
Adopt a minimal identity aggregate boundary optimized for common callers.

```go
type Identity interface {
    Register(ctx context.Context, req RegisterRequest) (AccountView, error)
    Login(ctx context.Context, req LoginRequest) (SessionView, error)
}
```

The module owns:
- account-name taken policy (cache + DB fallback)
- account/password atomic write behavior
- password hash/compare policy
- session token issuance on successful auth

## Dependency Strategy
Category: **Local-substitutable**.

Ports owned by identity module:
- `AccountStore`
- `AccountPasswordStore`
- `TakenNameIndex`
- `PasswordHasher`
- `TokenIssuer`
- `UnitOfWork`

Adapters:
- Production: MySQL repositories, Redis taken-name set, bcrypt hasher, JWT issuer.
- Tests: local DB substitute or in-memory stores, in-memory taken-name index, deterministic token issuer.

## Migration Plan
1. Introduce identity boundary interfaces and domain DTOs (`RegisterRequest`, `LoginRequest`, views).
2. Move existing create/login logic behind identity boundary.
3. Update gRPC handler to call identity boundary only.
4. Remove direct imports of cache/repo details from transport layer.
5. Consolidate auth/account errors into module-level error policy.

## Test Plan
Boundary tests to add:
- Register success writes account + password and returns view.
- Register rejects taken account names (cache hit and DB fallback path).
- Login returns session for valid credentials.
- Login rejects invalid password.
- Register failure rolls back partial writes.

Adapter contract tests:
- Taken-name cache set/has behavior.
- Repository uniqueness and lookup behavior.

Old tests to delete:
- Any helper-only tests around internal cache fallback once boundary tests cover behavior.

## Implementation Recommendations
- Keep identity as the only module that decides account-name uniqueness semantics.
- Keep token issuance and hash policy injected through ports.
- Avoid returning persistence structs from identity API.

## Open Questions
- Should account-name normalization (case folding/trim) be identity policy now?
- Should login support account lockout/rate-limit in this module or another boundary?
