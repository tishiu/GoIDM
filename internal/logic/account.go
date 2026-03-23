package logic

import (
	"GOIDM/internal/dataaccess/cache"
	"GOIDM/internal/dataaccess/database"
	"GOIDM/internal/generated/grpc/goidm"
	"GOIDM/internal/utils"
	"context"
	"errors"

	"github.com/doug-martin/goqu/v9"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type RegisterRequest struct {
	AccountName string
	Password    string
}

type AccountView struct {
	ID          uint64
	AccountName string
}

type LoginRequest struct {
	AccountName string
	Password    string
}

type SessionView struct {
	Account AccountView
	Token   string
}

type CreateAccountParams = RegisterRequest

type CreateAccountOutput struct {
	ID          uint64
	AccountName string
}

type CreateSessionParams = LoginRequest

type CreateSessionOutput struct {
	Account *goidm.Account
	Token   string
}

type Identity interface {
	Register(ctx context.Context, request RegisterRequest) (AccountView, error)
	Login(ctx context.Context, request LoginRequest) (SessionView, error)
}

// Account is kept for backward compatibility with existing wiring and callers.
type Account interface {
	Identity
	CreateAccount(ctx context.Context, params CreateAccountParams) (CreateAccountOutput, error)
	CreateSession(ctx context.Context, params CreateSessionParams) (CreateSessionOutput, error)
}

type account struct {
	uow                       UnitOfWork
	takenAccountNameCache     cache.TakenAccountName
	accountDataAccessor       database.AccountDataAccessor
	accountPasswordDataAccess database.AccountPasswordDataAccessor
	hashLogic                 Hash
	tokenLogic                Token
	logger                    *zap.Logger
}

func NewAccount(goquDatabase *goqu.Database, takenAccountNameCache cache.TakenAccountName, accountDataAccessor database.AccountDataAccessor,
	accountPasswordDataAccessor database.AccountPasswordDataAccessor, hashLogic Hash, tokenLogic Token, logger *zap.Logger) Account {
	return &account{
		uow:                       NewUnitOfWork(goquDatabase),
		takenAccountNameCache:     takenAccountNameCache,
		accountDataAccessor:       accountDataAccessor,
		accountPasswordDataAccess: accountPasswordDataAccessor,
		hashLogic:                 hashLogic,
		tokenLogic:                tokenLogic,
		logger:                    logger,
	}
}

func (a account) accountViewToProto(account AccountView) *goidm.Account {
	return &goidm.Account{
		Id:          account.ID,
		AccountName: account.AccountName,
	}
}

func (a *account) isAccountNameTaken(ctx context.Context, accountName string) (bool, error) {
	logger := utils.LoggerWithContext(ctx, a.logger).With(zap.String("account_name", accountName))

	accountNameTaken, err := a.takenAccountNameCache.Has(ctx, accountName)
	if err != nil {
		logger.With(zap.Error(err)).Warn("failed to get account name from taken set in cache, will fall back to database")
	} else if accountNameTaken {
		return true, nil
	}

	if _, err := a.accountDataAccessor.GetAccountByAccountName(ctx, accountName); err != nil {
		if errors.Is(err, database.ErrAccountNotFound) {
			return false, nil
		}
		return false, err
	}

	if err := a.takenAccountNameCache.Add(ctx, accountName); err != nil {
		logger.With(zap.Error(err)).Warn("failed to set account name into taken set in cache")
	}
	return true, nil
}

func (a *account) Register(ctx context.Context, request RegisterRequest) (AccountView, error) {
	accountNameTaken, err := a.isAccountNameTaken(ctx, request.AccountName)
	if err != nil {
		return AccountView{}, status.Error(codes.Internal, "failed to check if account name is taken")
	}
	if accountNameTaken {
		return AccountView{}, status.Error(codes.AlreadyExists, "account name is already taken")
	}

	var accountID uint64
	err = a.uow.Do(ctx, func(txDatabase database.Database) error {
		accountID, err = a.accountDataAccessor.WithDatabase(txDatabase).CreateAccount(ctx, database.Account{
			AccountName: request.AccountName,
		})
		if err != nil {
			return err
		}

		hashedPassword, hashErr := a.hashLogic.Hash(ctx, request.Password)
		if hashErr != nil {
			return hashErr
		}

		return a.accountPasswordDataAccess.WithDatabase(txDatabase).CreateAccountPassword(ctx, database.AccountPassword{
			OfAccountID: accountID,
			Hash:        hashedPassword,
		})
	})
	if err != nil {
		return AccountView{}, err
	}

	return AccountView{ID: accountID, AccountName: request.AccountName}, nil
}

func (a *account) Login(ctx context.Context, request LoginRequest) (SessionView, error) {
	existingAccount, err := a.accountDataAccessor.GetAccountByAccountName(ctx, request.AccountName)
	if err != nil {
		return SessionView{}, err
	}

	existingAccountPassword, err := a.accountPasswordDataAccess.GetAccountPassword(ctx, existingAccount.ID)
	if err != nil {
		return SessionView{}, err
	}

	isHashEqual, err := a.hashLogic.IsHashEqual(ctx, request.Password, existingAccountPassword.Hash)
	if err != nil {
		return SessionView{}, err
	}
	if !isHashEqual {
		return SessionView{}, status.Error(codes.Unauthenticated, "incorrect password")
	}

	issuedToken, err := a.tokenLogic.Issue(ctx, existingAccount.ID)
	if err != nil {
		return SessionView{}, err
	}

	return SessionView{
		Account: AccountView{
			ID:          existingAccount.ID,
			AccountName: existingAccount.AccountName,
		},
		Token: issuedToken.Value,
	}, nil
}

func (a *account) CreateAccount(ctx context.Context, params CreateAccountParams) (CreateAccountOutput, error) {
	output, err := a.Register(ctx, RegisterRequest(params))
	if err != nil {
		return CreateAccountOutput{}, err
	}
	return CreateAccountOutput{ID: output.ID, AccountName: output.AccountName}, nil
}

func (a *account) CreateSession(ctx context.Context, params CreateSessionParams) (CreateSessionOutput, error) {
	output, err := a.Login(ctx, LoginRequest(params))
	if err != nil {
		return CreateSessionOutput{}, err
	}
	return CreateSessionOutput{
		Account: a.accountViewToProto(output.Account),
		Token:   output.Token,
	}, nil
}
