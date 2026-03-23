package logic

import (
	"GOIDM/internal/dataaccess/database"
	"context"

	"github.com/doug-martin/goqu/v9"
)

type UnitOfWork interface {
	Do(ctx context.Context, fn func(database.Database) error) error
}

type unitOfWork struct {
	goquDatabase *goqu.Database
}

func NewUnitOfWork(goquDatabase *goqu.Database) UnitOfWork {
	return unitOfWork{
		goquDatabase: goquDatabase,
	}
}

func (u unitOfWork) Do(_ context.Context, fn func(database.Database) error) error {
	return u.goquDatabase.WithTx(func(txDatabase *goqu.TxDatabase) error {
		return fn(txDatabase)
	})
}
