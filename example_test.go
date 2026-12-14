package dbx_test

import (
	"context"
	"fmt"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/ziflex/dbx"
)

func ExampleFromContext() {
	pool, _, err := sqlmock.New()
	if err != nil {
		panic(err)
	}
	defer pool.Close()

	db := dbx.New(pool)
	child, cancel := context.WithCancel(db.Context(context.Background()))
	ctx := dbx.FromContext(child)
	fmt.Println(ctx.Executor() == db)
	cancel()
	fmt.Println(ctx.Err())
	// Output:
	// true
	// context canceled
}

func ExampleTransaction() {
	pool, mock, err := sqlmock.New()
	if err != nil {
		panic(err)
	}
	defer pool.Close()

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE users").WithArgs("Alice", 1).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()

	db := dbx.New(pool)
	err = dbx.Transaction(context.Background(), db, func(outer dbx.Context) error {
		child, cancel := context.WithTimeout(outer, time.Second)
		defer cancel()

		return dbx.Transaction(child, db, func(inner dbx.Context) error {
			fmt.Println(inner.Executor() == outer.Executor())
			_, err := inner.Executor().ExecContext(inner, "UPDATE users SET name = $1 WHERE id = $2", "Alice", 1)

			return err
		})
	})
	if err != nil {
		panic(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		panic(err)
	}
	// Output:
	// true
}
