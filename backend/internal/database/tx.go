package database

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Tx captures the minimal transaction lifecycle needed by WithTx.
type Tx interface {
	Commit(ctx context.Context) error
	Rollback(ctx context.Context) error
}

// TxBeginner is implemented by *pgxpool.Pool (via PoolTxBeginner) and test doubles.
type TxBeginner interface {
	BeginTx(ctx context.Context) (Tx, error)
}

// ExecTx wraps a pgx.Tx function inside a managed transaction with automatic rollback on error or panic.
func ExecTx(ctx context.Context, beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}, fn func(tx pgx.Tx) error) (err error) {
	tx, err := beginner.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}

// WithTx runs fn inside a generic TxBeginner transaction with safe rollback on error or panic.
func WithTx(ctx context.Context, beginner TxBeginner, fn func(tx Tx) error) (err error) {
	tx, err := beginner.BeginTx(ctx)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback(ctx)
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback(ctx)
		}
	}()

	if err = fn(tx); err != nil {
		return err
	}
	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}
	return nil
}
