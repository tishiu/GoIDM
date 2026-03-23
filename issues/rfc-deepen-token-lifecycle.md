# RFC: Deepen Token Key Lifecycle Module

## Problem
Token behavior currently combines key generation, key persistence, key cache read-through, JWT signing, and JWT verification in one implementation (`internal/logic/token.go`). Startup side effects and runtime validation policy are tightly coupled.

Current hotspots include:
- `internal/logic/token.go`
- `internal/dataaccess/cache/token_public_key.go`
- `internal/dataaccess/database/token_public_key.go`

## Why Current Design Is Shallow / Hard To Test
- Startup key creation and runtime token validation are mixed.
- Cache miss path and DB lookup logic are embedded in token flow.
- Clock-driven expiration and claim parsing are not isolated for deterministic tests.

## Proposed Module Boundary
Adopt a minimal caller-facing boundary with hidden keyring internals.

```go
type TokenService interface {
    Issue(ctx context.Context, accountID uint64) (IssuedToken, error)
    Verify(ctx context.Context, token string) (VerifiedToken, error)
}

type IssuedToken struct {
    Value     string
    ExpiresAt time.Time
}

type VerifiedToken struct {
    AccountID uint64
    ExpiresAt time.Time
}
```

Internal ports:
- `KeyStore`
- `KeyCache`
- `Clock`
- optional `KeyRing` for current key resolution and future rotation

## Dependency Strategy
Category: **Local-substitutable**.

Adapters:
- Production: DB-backed key store + Redis cache + RSA signer/verifier.
- Tests: in-memory key store/cache and deterministic clock/key material.

## Migration Plan
1. Split key lifecycle logic from token issue/verify orchestration internally.
2. Keep external API as `Issue` and `Verify` for stability.
3. Move cache read-through policy behind key port.
4. Update account/session logic to depend only on `TokenService`.
5. Prepare optional extension point for key rotation.

## Test Plan
Boundary tests to add:
- Issue returns valid token and expected expiry.
- Verify returns account id and expiry for valid token.
- Verify rejects invalid signature and malformed claims.
- Cache miss falls back to key store and then populates cache.

Adapter contract tests:
- key store create/get semantics.
- cache get/set semantics including miss handling.

Old tests to delete:
- Any low-level JWT helper tests that become redundant after boundary coverage.

## Implementation Recommendations
- Keep JWT claim parsing and validation policy inside token module.
- Keep key persistence/caching behind ports.
- Keep caller API minimal (`Issue`, `Verify`) for transport simplicity.

## Open Questions
- Is key rotation in-scope for this phase or a separate RFC?
- Should expired token error semantics be differentiated from generic invalid token?
