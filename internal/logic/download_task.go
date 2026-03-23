package logic

import (
	"GOIDM/internal/configs"
	"GOIDM/internal/dataaccess/database"
	"GOIDM/internal/dataaccess/file"
	"GOIDM/internal/dataaccess/mq/producer"
	"GOIDM/internal/generated/grpc/goidm"
	"GOIDM/internal/utils"
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/doug-martin/goqu/v9"
	"github.com/gammazero/workerpool"
	"go.uber.org/zap"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	downloadTaskMetadataFieldNameFileName = "file-name"
)

type CreateDownloadTaskCmd struct {
	DownloadType goidm.DownloadType
	URL          string
}

type ListDownloadTasksQuery struct {
	Offset uint64
	Limit  uint64
}

type UpdateDownloadTaskCmd struct {
	DownloadTaskID uint64
	URL            string
}

type DownloadTaskView struct {
	ID             uint64
	OfAccount      AccountView
	DownloadType   goidm.DownloadType
	URL            string
	DownloadStatus goidm.DownloadStatus
}

type DownloadTaskPage struct {
	TotalDownloadTaskCount uint64
	DownloadTaskList       []*DownloadTaskView
}

type CreateDownloadTaskParams struct {
	Token        string
	DownloadType goidm.DownloadType
	URL          string
}

type CreateDownloadTaskOutput struct {
	DownloadTask *goidm.DownloadTask
}

type GetDownloadTaskListParams struct {
	Token  string
	Offset uint64
	Limit  uint64
}

type GetDownloadTaskListOutput struct {
	TotalDownloadTaskCount uint64
	DownloadTaskList       []*goidm.DownloadTask
}

type UpdateDownloadTaskParams struct {
	Token          string
	DownloadTaskID uint64
	URL            string
}

type UpdateDownloadTaskOutput struct {
	DownloadTask *goidm.DownloadTask
}

type DeleteDownloadTaskParams struct {
	Token          string
	DownloadTaskID uint64
}

type GetDownloadTaskFileParams struct {
	Token          string
	DownloadTaskID uint64
}

type DownloadWorkflow interface {
	CreateTask(ctx context.Context, token string, cmd CreateDownloadTaskCmd) (*DownloadTaskView, error)
	ListTasks(ctx context.Context, token string, query ListDownloadTasksQuery) (DownloadTaskPage, error)
	UpdateTask(ctx context.Context, token string, cmd UpdateDownloadTaskCmd) (*DownloadTaskView, error)
	DeleteTask(ctx context.Context, token string, downloadTaskID uint64) error
	FetchFile(ctx context.Context, token string, downloadTaskID uint64) (io.ReadCloser, error)
	ExecutePending(ctx context.Context) error
	ExecuteTask(ctx context.Context, downloadTaskID uint64) error
	ResetStuckTasks(ctx context.Context) error
}

// DownloadTask is kept for backward compatibility with existing callers.
type DownloadTask interface {
	DownloadWorkflow
	CreateDownloadTask(context.Context, CreateDownloadTaskParams) (CreateDownloadTaskOutput, error)
	GetDownloadTaskList(context.Context, GetDownloadTaskListParams) (GetDownloadTaskListOutput, error)
	UpdateDownloadTask(context.Context, UpdateDownloadTaskParams) (UpdateDownloadTaskOutput, error)
	DeleteDownloadTask(context.Context, DeleteDownloadTaskParams) error
	ExecuteAllPendingDownloadTask(context.Context) error
	ExecuteDownloadTask(context.Context, uint64) error
	GetDownloadTaskFile(context.Context, GetDownloadTaskFileParams) (io.ReadCloser, error)
	UpdateDownloadingAndFailedDownloadTaskStatusToPending(context.Context) error
}

type downloadTask struct {
	uow                         UnitOfWork
	tokenLogic                  Token
	accountDataAccessor         database.AccountDataAccessor
	downloadTaskDataAccessor    database.DownloadTaskDataAccessor
	downloadTaskCreatedProducer producer.DownloadTaskCreatedProducer
	fileClient                  file.Client
	cronConfig                  configs.Cron
	logger                      *zap.Logger
}

func NewDownloadTask(tokenLogic Token, accountDataAccessor database.AccountDataAccessor, downloadTaskDataAccessor database.DownloadTaskDataAccessor,
	downloadTaskCreatedProducer producer.DownloadTaskCreatedProducer, goquDatabase *goqu.Database, fileClient file.Client,
	cronConfig configs.Cron, logger *zap.Logger) DownloadTask {
	return &downloadTask{
		uow:                         NewUnitOfWork(goquDatabase),
		tokenLogic:                  tokenLogic,
		accountDataAccessor:         accountDataAccessor,
		downloadTaskDataAccessor:    downloadTaskDataAccessor,
		downloadTaskCreatedProducer: downloadTaskCreatedProducer,
		fileClient:                  fileClient,
		cronConfig:                  cronConfig,
		logger:                      logger,
	}
}

func (d downloadTask) databaseDownloadTaskToView(downloadTask database.DownloadTask, account database.Account) *DownloadTaskView {
	return &DownloadTaskView{
		ID: downloadTask.ID,
		OfAccount: AccountView{
			ID:          account.ID,
			AccountName: account.AccountName,
		},
		DownloadType:   downloadTask.DownloadType,
		URL:            downloadTask.URL,
		DownloadStatus: downloadTask.DownloadStatus,
	}
}

func (d downloadTask) downloadTaskViewToProto(downloadTask *DownloadTaskView) *goidm.DownloadTask {
	return &goidm.DownloadTask{
		Id: downloadTask.ID,
		OfAccount: &goidm.Account{
			Id:          downloadTask.OfAccount.ID,
			AccountName: downloadTask.OfAccount.AccountName,
		},
		DownloadType:   downloadTask.DownloadType,
		Url:            downloadTask.URL,
		DownloadStatus: downloadTask.DownloadStatus,
	}
}

func (d downloadTask) CreateTask(ctx context.Context, token string, cmd CreateDownloadTaskCmd) (*DownloadTaskView, error) {
	verifiedToken, err := d.tokenLogic.Verify(ctx, token)
	if err != nil {
		return nil, err
	}
	account, err := d.accountDataAccessor.GetAccountByID(ctx, verifiedToken.AccountID)
	if err != nil {
		return nil, err
	}

	downloadTask := database.DownloadTask{
		OfAccountID:    verifiedToken.AccountID,
		DownloadType:   cmd.DownloadType,
		URL:            cmd.URL,
		DownloadStatus: goidm.DownloadStatus_Pending,
		Metadata: database.JSON{
			Data: make(map[string]any),
		},
	}

	err = d.uow.Do(ctx, func(txDatabase database.Database) error {
		downloadTaskID, createDownloadTaskErr := d.downloadTaskDataAccessor.
			WithDatabase(txDatabase).
			CreateDownloadTask(ctx, downloadTask)
		if createDownloadTaskErr != nil {
			return createDownloadTaskErr
		}
		downloadTask.ID = downloadTaskID
		return d.downloadTaskCreatedProducer.Produce(ctx, downloadTaskID)
	})
	if err != nil {
		return nil, err
	}
	return d.databaseDownloadTaskToView(downloadTask, account), nil
}

func (d downloadTask) ListTasks(ctx context.Context, token string, query ListDownloadTasksQuery) (DownloadTaskPage, error) {
	verifiedToken, err := d.tokenLogic.Verify(ctx, token)
	if err != nil {
		return DownloadTaskPage{}, err
	}
	account, err := d.accountDataAccessor.GetAccountByID(ctx, verifiedToken.AccountID)
	if err != nil {
		return DownloadTaskPage{}, err
	}
	totalDownloadTaskCount, err := d.downloadTaskDataAccessor.GetDownloadTaskCountOfAccount(ctx, verifiedToken.AccountID)
	if err != nil {
		return DownloadTaskPage{}, err
	}
	downloadTaskList, err := d.downloadTaskDataAccessor.GetDownloadTaskListOfAccount(ctx, verifiedToken.AccountID, query.Offset, query.Limit)
	if err != nil {
		return DownloadTaskPage{}, err
	}

	output := DownloadTaskPage{
		TotalDownloadTaskCount: totalDownloadTaskCount,
		DownloadTaskList:       make([]*DownloadTaskView, 0, len(downloadTaskList)),
	}
	for _, item := range downloadTaskList {
		output.DownloadTaskList = append(output.DownloadTaskList, d.databaseDownloadTaskToView(item, account))
	}
	return output, nil
}

func (d downloadTask) UpdateTask(ctx context.Context, token string, cmd UpdateDownloadTaskCmd) (*DownloadTaskView, error) {
	verifiedToken, err := d.tokenLogic.Verify(ctx, token)
	if err != nil {
		return nil, err
	}
	account, err := d.accountDataAccessor.GetAccountByID(ctx, verifiedToken.AccountID)
	if err != nil {
		return nil, err
	}

	var output *DownloadTaskView
	err = d.uow.Do(ctx, func(txDatabase database.Database) error {
		downloadTask, getDownloadTaskWithXLockErr := d.downloadTaskDataAccessor.WithDatabase(txDatabase).GetDownloadTaskWithXLock(ctx, cmd.DownloadTaskID)
		if getDownloadTaskWithXLockErr != nil {
			return getDownloadTaskWithXLockErr
		}
		if downloadTask.OfAccountID != verifiedToken.AccountID {
			return status.Error(codes.PermissionDenied, "trying to update a download task the account does not own")
		}
		downloadTask.URL = cmd.URL
		output = d.databaseDownloadTaskToView(downloadTask, account)
		return d.downloadTaskDataAccessor.WithDatabase(txDatabase).UpdateDownloadTask(ctx, downloadTask)
	})
	if err != nil {
		return nil, err
	}
	return output, nil
}

func (d downloadTask) DeleteTask(ctx context.Context, token string, downloadTaskID uint64) error {
	verifiedToken, err := d.tokenLogic.Verify(ctx, token)
	if err != nil {
		return err
	}

	return d.uow.Do(ctx, func(txDatabase database.Database) error {
		downloadTask, getDownloadTaskWithXLockErr := d.downloadTaskDataAccessor.WithDatabase(txDatabase).
			GetDownloadTaskWithXLock(ctx, downloadTaskID)
		if getDownloadTaskWithXLockErr != nil {
			return getDownloadTaskWithXLockErr
		}
		if downloadTask.OfAccountID != verifiedToken.AccountID {
			return status.Error(codes.PermissionDenied, "trying to delete a download task the account does not own")
		}
		return d.downloadTaskDataAccessor.WithDatabase(txDatabase).DeleteDownloadTask(ctx, downloadTaskID)
	})
}

func (d downloadTask) ExecutePending(ctx context.Context) error {
	logger := utils.LoggerWithContext(ctx, d.logger)

	pendingDownloadTaskIDList, err := d.downloadTaskDataAccessor.GetPendingDownloadTaskIDList(ctx)
	if err != nil {
		return err
	}
	if len(pendingDownloadTaskIDList) == 0 {
		logger.Info("no pending download task found")
		return nil
	}

	logger.
		With(zap.Int("len(pending_download_task_id_list)", len(pendingDownloadTaskIDList))).
		Info("pending download task found")

	workerPool := workerpool.New(d.cronConfig.ExecuteAllPendingDownloadTask.ConcurrencyLimit)
	for _, id := range pendingDownloadTaskIDList {
		downloadTaskID := id
		workerPool.Submit(func() {
			if executeDownloadTaskErr := d.ExecuteTask(ctx, downloadTaskID); executeDownloadTaskErr != nil {
				logger.
					With(zap.Uint64("download_task_id", downloadTaskID)).
					With(zap.Error(executeDownloadTaskErr)).
					Error("failed to execute download_task")
			}
		})
	}
	workerPool.StopWait()
	return nil
}

func (d downloadTask) updateDownloadTaskStatusFromPendingToDownloading(ctx context.Context, id uint64) (bool, database.DownloadTask, error) {
	var (
		logger       = utils.LoggerWithContext(ctx, d.logger).With(zap.Uint64("id", id))
		updated      = false
		downloadTask database.DownloadTask
	)

	txErr := d.uow.Do(ctx, func(txDatabase database.Database) error {
		downloadTaskInTx, err := d.downloadTaskDataAccessor.WithDatabase(txDatabase).GetDownloadTaskWithXLock(ctx, id)
		if err != nil {
			if errors.Is(err, database.ErrDownloadTaskNotFound) {
				logger.Warn("download task not found, will skip")
				return nil
			}
			logger.With(zap.Error(err)).Error("failed to get download task")
			return err
		}
		if downloadTaskInTx.DownloadStatus != goidm.DownloadStatus_Pending {
			logger.Warn("download task is not in pending status, will not execute")
			updated = false
			return nil
		}
		downloadTaskInTx.DownloadStatus = goidm.DownloadStatus_Downloading
		if err := d.downloadTaskDataAccessor.WithDatabase(txDatabase).UpdateDownloadTask(ctx, downloadTaskInTx); err != nil {
			logger.With(zap.Error(err)).Error("failed to update download task")
			return err
		}
		downloadTask = downloadTaskInTx
		updated = true
		return nil
	})
	if txErr != nil {
		return false, database.DownloadTask{}, txErr
	}
	return updated, downloadTask, nil
}

func (d downloadTask) updateDownloadTaskStatusToFailed(ctx context.Context, downloadTask database.DownloadTask) {
	logger := utils.LoggerWithContext(ctx, d.logger).With(zap.Uint64("id", downloadTask.ID))

	downloadTask.DownloadStatus = goidm.DownloadStatus_Failed
	updateDownloadTaskErr := d.downloadTaskDataAccessor.UpdateDownloadTask(ctx, downloadTask)
	if updateDownloadTaskErr != nil {
		logger.With(zap.Error(updateDownloadTaskErr)).Warn("failed to update download task status to failed")
	}
}

func (d downloadTask) ExecuteTask(ctx context.Context, id uint64) error {
	logger := utils.LoggerWithContext(ctx, d.logger).With(zap.Uint64("id", id))

	updated, downloadTask, err := d.updateDownloadTaskStatusFromPendingToDownloading(ctx, id)
	if err != nil {
		return err
	}
	if !updated {
		return nil
	}

	var downloader Downloader
	//nolint:exhaustive // No need to check unsupported download type
	switch downloadTask.DownloadType {
	case goidm.DownloadType_HTTP:
		downloader = NewHTTPDownloader(downloadTask.URL, d.logger)
	default:
		logger.With(zap.Any("download_type", downloadTask.DownloadType)).Error("unsupported download type")
		d.updateDownloadTaskStatusToFailed(ctx, downloadTask)
		return nil
	}

	fileName := fmt.Sprintf("download_file_%d", id)
	fileWriteCloser, err := d.fileClient.Write(ctx, fileName)
	if err != nil {
		logger.With(zap.Error(err)).Error("failed to get download file writer")
		d.updateDownloadTaskStatusToFailed(ctx, downloadTask)
		return err
	}
	defer fileWriteCloser.Close()

	metadata, err := downloader.Download(ctx, fileWriteCloser)
	if err != nil {
		logger.With(zap.Error(err)).Error("failed to download")
		d.updateDownloadTaskStatusToFailed(ctx, downloadTask)
		return err
	}
	metadata[downloadTaskMetadataFieldNameFileName] = fileName

	downloadTask.DownloadStatus = goidm.DownloadStatus_Success
	downloadTask.Metadata = database.JSON{Data: metadata}
	if err := d.downloadTaskDataAccessor.UpdateDownloadTask(ctx, downloadTask); err != nil {
		logger.With(zap.Error(err)).Error("failed to update download task status to success")
		return err
	}
	logger.Info("download task executed successfully")
	return nil
}

func (d downloadTask) FetchFile(ctx context.Context, token string, downloadTaskID uint64) (io.ReadCloser, error) {
	verifiedToken, err := d.tokenLogic.Verify(ctx, token)
	if err != nil {
		return nil, err
	}

	downloadTask, err := d.downloadTaskDataAccessor.GetDownloadTask(ctx, downloadTaskID)
	if err != nil {
		return nil, err
	}
	if downloadTask.OfAccountID != verifiedToken.AccountID {
		return nil, status.Error(codes.PermissionDenied, "trying to get file of a download task the account does not own")
	}
	if downloadTask.DownloadStatus != goidm.DownloadStatus_Success {
		return nil, status.Error(codes.InvalidArgument, "download task does not have status of success")
	}

	downloadTaskMetadata, ok := downloadTask.Metadata.Data.(map[string]any)
	if !ok {
		return nil, status.Error(codes.Internal, "download task metadata is not a map[string]any")
	}
	fileName, ok := downloadTaskMetadata[downloadTaskMetadataFieldNameFileName]
	if !ok {
		return nil, status.Error(codes.Internal, "download task metadata does not contain file name")
	}
	return d.fileClient.Read(ctx, fileName.(string))
}

func (d downloadTask) ResetStuckTasks(ctx context.Context) error {
	return d.downloadTaskDataAccessor.UpdateDownloadingAndFailedDownloadTaskStatusToPending(ctx)
}

func (d downloadTask) CreateDownloadTask(ctx context.Context, params CreateDownloadTaskParams) (CreateDownloadTaskOutput, error) {
	view, err := d.CreateTask(ctx, params.Token, CreateDownloadTaskCmd{
		DownloadType: params.DownloadType,
		URL:          params.URL,
	})
	if err != nil {
		return CreateDownloadTaskOutput{}, err
	}
	return CreateDownloadTaskOutput{
		DownloadTask: d.downloadTaskViewToProto(view),
	}, nil
}

func (d downloadTask) GetDownloadTaskList(ctx context.Context, params GetDownloadTaskListParams) (GetDownloadTaskListOutput, error) {
	page, err := d.ListTasks(ctx, params.Token, ListDownloadTasksQuery{
		Offset: params.Offset,
		Limit:  params.Limit,
	})
	if err != nil {
		return GetDownloadTaskListOutput{}, err
	}

	downloadTaskList := make([]*goidm.DownloadTask, 0, len(page.DownloadTaskList))
	for _, item := range page.DownloadTaskList {
		downloadTaskList = append(downloadTaskList, d.downloadTaskViewToProto(item))
	}
	return GetDownloadTaskListOutput{
		TotalDownloadTaskCount: page.TotalDownloadTaskCount,
		DownloadTaskList:       downloadTaskList,
	}, nil
}

func (d downloadTask) UpdateDownloadTask(ctx context.Context, params UpdateDownloadTaskParams) (UpdateDownloadTaskOutput, error) {
	view, err := d.UpdateTask(ctx, params.Token, UpdateDownloadTaskCmd{
		DownloadTaskID: params.DownloadTaskID,
		URL:            params.URL,
	})
	if err != nil {
		return UpdateDownloadTaskOutput{}, err
	}
	return UpdateDownloadTaskOutput{
		DownloadTask: d.downloadTaskViewToProto(view),
	}, nil
}

func (d downloadTask) DeleteDownloadTask(ctx context.Context, params DeleteDownloadTaskParams) error {
	return d.DeleteTask(ctx, params.Token, params.DownloadTaskID)
}

func (d downloadTask) ExecuteAllPendingDownloadTask(ctx context.Context) error {
	return d.ExecutePending(ctx)
}

func (d downloadTask) ExecuteDownloadTask(ctx context.Context, id uint64) error {
	return d.ExecuteTask(ctx, id)
}

func (d downloadTask) GetDownloadTaskFile(ctx context.Context, params GetDownloadTaskFileParams) (io.ReadCloser, error) {
	return d.FetchFile(ctx, params.Token, params.DownloadTaskID)
}

func (d downloadTask) UpdateDownloadingAndFailedDownloadTaskStatusToPending(ctx context.Context) error {
	return d.ResetStuckTasks(ctx)
}
