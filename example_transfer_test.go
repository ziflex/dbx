package dbx_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"

	"github.com/ziflex/dbx"
)

// transferFunds is the transaction example from the README.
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

func TestTransferFunds(t *testing.T) {
	t.Run("rejects nonpositive amounts before beginning", func(t *testing.T) {
		database, _ := newSQLMock(t)
		db := dbx.New(database)
		for _, cents := range []int64{0, -1} {
			err := transferFunds(context.Background(), db, 1, 2, cents)
			require.ErrorContains(t, err, "must be positive")
		}
	})

	for _, tc := range []struct {
		name   string
		debit  int64
		credit int64
	}{
		{"commits both updates", 1, 1},
		{"rolls back on insufficient funds", 0, 0},
		{"rolls back when destination is missing", 1, 0},
		{"rolls back when debit affects multiple accounts", 2, 0},
		{"rolls back when credit affects multiple accounts", 1, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database, mock := newSQLMock(t)
			mock.ExpectBegin()
			mock.ExpectExec("UPDATE accounts SET balance_cents = balance_cents -").
				WithArgs(100, 1).WillReturnResult(sqlmock.NewResult(0, tc.debit))
			if tc.debit == 1 {
				mock.ExpectExec(`UPDATE accounts SET balance_cents = balance_cents \+`).
					WithArgs(100, 2).WillReturnResult(sqlmock.NewResult(0, tc.credit))
			}

			commit := tc.debit == 1 && tc.credit == 1
			if commit {
				mock.ExpectCommit()
			} else {
				mock.ExpectRollback()
			}

			err := transferFunds(context.Background(), dbx.New(database), 1, 2, 100)
			if commit {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "expected one updated row")
			}
		})
	}
}
