# Changelog

## Unreleased

- Standard Go context wrappers now preserve the nearest dbx executor. Nested
  operations using a derived context reuse the active transaction. Use
  `WithNewTransaction()` when an independent commit is intentional.
- **Compatibility note.** `FromContext` and `NewContextFrom` still return a
  direct `dbx.Context` unchanged. Indirect lookup, including after `WithContext`,
  now returns a new wrapper with the caller's values, deadline and cancellation.
  Use `Executor()` to access the shared executor. Code relying on the embedded
  context's identity or extra methods should retain the original context.
- The default database wrapper supports `Prepare` and `PrepareContext` as
  optional methods. The public interfaces are unchanged.
- Rollback now preserves other errors joined with `sql.ErrTxDone`. Only the
  exact sentinel is ignored when returning an operation error.
