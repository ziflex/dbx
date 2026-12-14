# dbx

A lightweight, context-aware abstraction layer for Go's `database/sql` package that simplifies database operations and transaction management.

[![Go Reference](https://pkg.go.dev/badge/github.com/ziflex/dbx.svg)](https://pkg.go.dev/github.com/ziflex/dbx)

## Table of Contents
- [Why dbx?](#why-dbx)
- [Design Philosophy](#design-philosophy)
- [Installation](#installation)
- [Key Concepts](#key-concepts)
- [Quick Start](#quick-start)
- [Working with Contexts](#working-with-contexts)
- [Transaction Management](#transaction-management)
- [Advanced Usage](#advanced-usage)
- [Testing](#testing)
- [API Reference](#api-reference)

## Why dbx?

The standard `database/sql` package is powerful but requires boilerplate code for common patterns. `dbx` addresses several pain points:

- **Context Management**: Eliminates the need to pass both `context.Context` and database connections separately
- **Transaction Handling**: Automatic transaction lifecycle management with transaction reuse for nested operations
- **Unified Interface**: Same API for both direct database operations and transactions
- **Testing**: Easier to mock and test database operations
- **Clean Architecture**: Promotes separation of concerns between business logic and data access

## Design Philosophy

`dbx` follows these core principles:

1. **Context-Driven**: Database connections and transactions are embedded within Go contexts
2. **Interface-Based**: Uses interfaces for maximum flexibility and testability
3. **Zero Magic**: Predictable behavior with no hidden surprises
4. **Minimal Overhead**: Thin layer that doesn't compromise performance
5. **Standard Library Compatible**: Works seamlessly with existing `database/sql` code

## Installation

```bash
go get github.com/ziflex/dbx@latest
```

## Key Concepts

### Database Interfaces
The `Database` interface provides connection management, transaction creation, and query execution. Context creation is exposed separately by `DatabaseWithContext`:
```go
type Database interface {
    io.Closer
    Beginner // Begins transactions
    Executor // Executes queries directly
}

type DatabaseWithContext interface {
    Database
    ContextCreator // Creates dbx.Context
}
```

### Context Interface
The `Context` interface extends Go's `context.Context` with database execution capabilities:
```go
type Context interface {
    context.Context
    Executor() Executor  // The database wrapper, transaction, or custom executor
}
```

### Executor Interface
The `Executor` interface abstracts both `*sql.DB` and `*sql.Tx` operations:
```go
type Executor interface {
    Exec(query string, args ...interface{}) (sql.Result, error)
    Query(query string, args ...interface{}) (*sql.Rows, error)
    QueryRow(query string, args ...interface{}) *sql.Row
    // ... context variants
}
```

This design allows your functions to work with both direct database connections and transactions without modification.

## Quick Start

Here's a complete example showing basic database operations:

```go
package main

import (
    "context"
    "database/sql"
    "fmt"
    "log"

    _ "github.com/lib/pq"
    "github.com/ziflex/dbx"
)

// User represents a user record
type User struct {
    ID    int
    Name  string
    Email string
}

// getUserNames demonstrates querying with dbx.Context
func getUserNames(ctx dbx.Context) ([]User, error) {
    executor := ctx.Executor()
    
    rows, err := executor.QueryContext(ctx, "SELECT id, name FROM users ORDER BY name")
    if err != nil {
        return nil, fmt.Errorf("failed to query users: %w", err)
    }
    defer rows.Close()
    
    var users []User
    for rows.Next() {
        var user User
        if err := rows.Scan(&user.ID, &user.Name); err != nil {
            return nil, fmt.Errorf("failed to scan user: %w", err)
        }
        users = append(users, user)
    }
    
    return users, rows.Err()
}

func main() {
    // Connect to database
    db, err := sql.Open("postgres", "postgres://user:password@localhost/dbname?sslmode=disable")
    if err != nil {
        log.Fatal(err)
    }
    defer db.Close()

    // Wrap with dbx
    dbxDB := dbx.New(db)
    
    // Create dbx context and query
    users, err := getUserNames(dbxDB.Context(context.Background()))
    if err != nil {
        log.Fatal(err)
    }
    
    fmt.Printf("Found %d users\n", len(users))
    for _, user := range users {
        fmt.Printf("- %s (ID: %d)\n", user.Name, user.ID)
    }
}
```

### Key Benefits Demonstrated:
- **Single Parameter**: Functions only need `dbx.Context` instead of separate context and database parameters
- **Consistent Interface**: Same API works for both direct DB operations and transactions
- **Better Error Handling**: Proper error wrapping and handling patterns

## Working with Contexts

`dbx` provides multiple ways to work with contexts, allowing flexibility in your application architecture.

### Direct Context Creation

Use the wrapper's `Context` method to bind an executor to a request.

```go
func directExample(ctx context.Context, sqlDB *sql.DB) (int, error) {
    db := dbx.New(sqlDB)
    return getUserCount(db.Context(ctx))
}

func getUserCount(ctx dbx.Context) (int, error) {
    var count int
    err := ctx.Executor().QueryRowContext(ctx, "SELECT COUNT(*) FROM users").Scan(&count)
    return count, err
}
```

### Context Extraction Pattern

Standard Go wrappers such as `context.WithValue`, `context.WithCancel`, and `context.WithTimeout` preserve the executor on contexts created by dbx. Recover it in a service that accepts a plain `context.Context` with `FromContext`.

```go
func serviceLayerExample(ctx context.Context) ([]User, error) {
    dbCtx := dbx.FromContext(ctx)
    if dbCtx == nil {
        return nil, fmt.Errorf("database context not found")
    }

    return getUserNames(dbCtx)
}

func usersWithTimeout(ctx context.Context, db dbx.DatabaseWithContext) ([]User, error) {
    child, cancel := context.WithTimeout(db.Context(ctx), time.Second)
    defer cancel()

    return serviceLayerExample(child)
}
```

### Context Helper Functions

- `dbx.Is(ctx)` and `dbx.As(ctx)` check whether the context directly implements `dbx.Context`.
- `dbx.FromContext(ctx)` returns a direct dbx context unchanged. For a derived context, it returns a new wrapper with the nearest executor and the caller's values, deadline, and cancellation. It returns nil if no executor is available.
- `dbx.WithContext(ctx, dbCtx)` explicitly attaches an executor, including one from a custom `dbx.Context`. The request state comes from `ctx`.

## Transaction Management

`dbx` provides transaction management with automatic lifecycle handling and transaction reuse for nested operations.

### Basic Transactions

```go
func createUserWithProfile(ctx context.Context, db dbx.Database, userName, email string) error {
    return dbx.Transaction(ctx, db, func(txCtx dbx.Context) error {
        // Insert user
        var userID int64
        err := txCtx.Executor().QueryRowContext(
            txCtx,
            "INSERT INTO users (name) VALUES ($1) RETURNING id",
            userName,
        ).Scan(&userID)
        if err != nil {
            return fmt.Errorf("failed to get user ID: %w", err)
        }
        
        // Insert profile
        _, err = txCtx.Executor().ExecContext(txCtx,
            "INSERT INTO profiles (user_id, email) VALUES ($1, $2)", userID, email)
        if err != nil {
            return fmt.Errorf("failed to insert profile: %w", err)
        }
        
        return nil
    })
}
```

### Transaction Reuse (Default Behavior)

Both transaction helpers reuse the transaction in the supplied context. Only the owner commits or rolls it back. Return nested errors to the owner when you want it to roll back.

```go
func processOrder(ctx context.Context, db dbx.Database, orderID int) error {
    return dbx.Transaction(ctx, db, func(tx dbx.Context) error {
        var processedID int
        err := tx.Executor().QueryRowContext(tx,
            "UPDATE orders SET status = $1 WHERE id = $2 RETURNING id", "processed", orderID,
        ).Scan(&processedID)
        if err != nil {
            return err
        }

        child, cancel := context.WithTimeout(tx, time.Second)
        defer cancel()
        return recordOrderEvent(child, db, processedID)
    })
}

func recordOrderEvent(ctx context.Context, db dbx.Database, orderID int) error {
    return dbx.Transaction(ctx, db, func(tx dbx.Context) error {
        _, err := tx.Executor().ExecContext(tx,
            "INSERT INTO order_events (order_id, event) VALUES ($1, $2)", orderID, "processed")
        return err
    })
}
```

**Multiple databases.** Reuse depends on the context alone. If `ctx` carries a transaction from pool A, `dbx.Transaction(ctx, poolB, op)` runs `op` on A. Pass `dbx.WithNewTransaction()` to start a separate transaction on B. Each transaction then commits or rolls back independently.

### Transactions with Return Values

Use `TransactionWithResult` when you need to return values from transactions:

```go
func createUserAndGetID(ctx context.Context, db dbx.Database, name string) (int64, error) {
    return dbx.TransactionWithResult(ctx, db, func(txCtx dbx.Context) (int64, error) {
        var userID int64
        err := txCtx.Executor().QueryRowContext(
            txCtx,
            "INSERT INTO users (name) VALUES ($1) RETURNING id",
            name,
        ).Scan(&userID)
        return userID, err
    })
}
```

## Advanced Usage

### Transaction Options

Isolation and read-only options apply when dbx creates a transaction. A reused transaction retains the options selected by its owner.

```go
func runReport(ctx context.Context, db dbx.Database, report dbx.Operation) error {
    return dbx.Transaction(ctx, db, report,
        dbx.WithReadOnly(true),
        dbx.WithIsolationLevel(sql.LevelSerializable),
    )
}

func runIndependent(ctx context.Context, db dbx.Database, op dbx.Operation) error {
    child, cancel := context.WithTimeout(ctx, 5*time.Second)
    defer cancel()

    return dbx.Transaction(child, db, op, dbx.WithNewTransaction())
}
```

`WithNewTransaction` creates an independent transaction. It does not create a savepoint. An outer transaction holds its connection, so a second transaction on the same pool needs another one. With `SetMaxOpenConns(1)` or an exhausted pool, a synchronous inner call can wait indefinitely. Allow spare connections and set a deadline.

### Error Handling Patterns

dbx rolls back transactions it creates when an operation returns an error or panics. A panic continues after cleanup. The original operation error is returned unchanged when rollback succeeds or returns exactly `sql.ErrTxDone`. Other rollback errors are joined with the operation error and can be inspected with `errors.Is`.

This [tested example](example_transfer_test.go) stores balances in integer cents. Each update must affect exactly one account. A missing destination therefore rolls back the debit.

```go
func transferFunds(ctx context.Context, db dbx.Database, fromID, toID int, cents int64) error {
    if cents <= 0 {
        return fmt.Errorf("transfer amount must be positive")
    }

    return dbx.Transaction(ctx, db, func(tx dbx.Context) error {
        update := func(query string, id int) error {
            result, err := tx.Executor().ExecContext(tx, query, cents, id)
            if err != nil {
                return fmt.Errorf("update account %d: %w", id, err)
            }

            n, err := result.RowsAffected()
            if err != nil {
                return fmt.Errorf("check update for account %d: %w", id, err)
            }
            if n != 1 {
                return fmt.Errorf("expected one updated row for account %d, got %d", id, n)
            }

            return nil
        }

        const debit = "UPDATE accounts SET balance_cents = balance_cents - $1 WHERE id = $2 AND balance_cents >= $1"
        const credit = "UPDATE accounts SET balance_cents = balance_cents + $1 WHERE id = $2"

        if err := update(debit, fromID); err != nil {
            return err
        }

        return update(credit, toID)
    })
}
```

### Working with Prepared Statements

The wrapper returned by `dbx.New`, `*sql.DB`, and `*sql.Tx` all support `Prepare` and `PrepareContext`. These methods are optional for custom executors. Check for the capability on the current executor so that prepared statements inside a transaction use its connection.

```go
type statementPreparer interface {
    PrepareContext(context.Context, string) (*sql.Stmt, error)
}

func batchInsertUsers(ctx dbx.Context, users []User) error {
    preparer, ok := ctx.Executor().(statementPreparer)
    if !ok {
        return fmt.Errorf("executor does not support prepared statements")
    }

    stmt, err := preparer.PrepareContext(
        ctx,
        "INSERT INTO users (name, email) VALUES ($1, $2)",
    )
    if err != nil {
        return err
    }
    defer stmt.Close()
    
    for _, user := range users {
        if _, err := stmt.ExecContext(ctx, user.Name, user.Email); err != nil {
            return fmt.Errorf("failed to insert user %s: %w", user.Name, err)
        }
    }
    
    return nil
}
```

## Testing

`dbx` works seamlessly with testing frameworks and mocking libraries:

### Using go-sqlmock

```go
func TestGetUserNames(t *testing.T) {
    // Create mock database
    mockDB, mock, err := sqlmock.New()
    require.NoError(t, err)
    defer mockDB.Close()
    
    // Setup expectations
    rows := sqlmock.NewRows([]string{"id", "name"}).
        AddRow(1, "Alice").
        AddRow(2, "Bob")
    mock.ExpectQuery("SELECT id, name FROM users").WillReturnRows(rows)
    
    // Test with dbx
    db := dbx.New(mockDB)
    users, err := getUserNames(db.Context(context.Background()))
    
    require.NoError(t, err)
    assert.Len(t, users, 2)
    assert.Equal(t, "Alice", users[0].Name)
    assert.Equal(t, "Bob", users[1].Name)
    
    // Verify all expectations met
    assert.NoError(t, mock.ExpectationsWereMet())
}
```

### Testing Transactions

```go
func TestMissingDestination(t *testing.T) {
    mockDB, mock, err := sqlmock.New()
    require.NoError(t, err)
    defer mockDB.Close()

    mock.ExpectBegin()
    mock.ExpectExec("UPDATE accounts SET balance_cents").
        WithArgs(100, 1).
        WillReturnResult(sqlmock.NewResult(0, 1))
    mock.ExpectExec("UPDATE accounts SET balance_cents").
        WithArgs(100, 2).
        WillReturnResult(sqlmock.NewResult(0, 0))
    mock.ExpectRollback()

    err = transferFunds(context.Background(), dbx.New(mockDB), 1, 2, 100)
    require.ErrorContains(t, err, "account 2")
    require.NoError(t, mock.ExpectationsWereMet())
}
```

## API Reference

### Core Functions

- `dbx.New(db *sql.DB) DatabaseWithContext` - Creates a new dbx database wrapper with context creation
- `dbx.Transaction(ctx context.Context, beginner Beginner, op Operation, opts ...Option) error` - Executes an operation in a transaction
- `dbx.TransactionWithResult[T](ctx context.Context, beginner Beginner, op OperationWithResult[T], opts ...Option) (T, error)` - Executes a transaction and returns a typed result

### Context Functions

- `dbx.NewContext(parent context.Context, exec Executor) Context` - Bind an executor to a parent context
- `dbx.NewDatabaseContext(parent context.Context, db Database) Context` - Bind a database, including one without a `Context` method
- `dbx.NewContextFrom(ctx context.Context, input any) Context` - Reuse the nearest executor or fall back to a `ContextCreator`, `Database`, or `Transactor`. An unsupported fallback panics if needed.
- `dbx.FromContext(ctx context.Context) Context` - Return a direct context or bind the nearest executor to the caller's context
- `dbx.WithContext(ctx context.Context, dbCtx Context) context.Context` - Embed the executor from `dbCtx` in `ctx`
- `dbx.Is(ctx context.Context) bool` - Check whether the context directly implements `dbx.Context`
- `dbx.As(ctx context.Context) (Context, bool)` - Type-assert a direct `dbx.Context`

### Transaction Options

- `dbx.WithIsolationLevel(level sql.IsolationLevel)` - Set transaction isolation level
- `dbx.WithReadOnly(readOnly bool)` - Set read-only flag
- `dbx.WithNewTransaction()` - Force creation of an independent transaction (disable reuse)

For complete API documentation, see [Go Reference](https://pkg.go.dev/github.com/ziflex/dbx).
