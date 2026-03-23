package grpc

import (
	"GOIDM/internal/configs"
	"GOIDM/internal/generated/grpc/goidm"
	"GOIDM/internal/logic"
	"context"
	"errors"
	"io"

	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

const (
	//nolint:gosec // This is just to specify the metadata name
	AuthTokenMetadataName = "GOIDM_AUTH"
)

type Handler struct {
	goidm.UnimplementedGOIDMServiceServer
	accountLogic                                 logic.Account
	downloadTaskLogic                            logic.DownloadTask
	getDownloadTaskFileResponseBufferSizeInBytes uint64
}

func NewHandler(accountLogic logic.Account, downloadTaskLogic logic.DownloadTask, grpcConfig configs.GRPC) (goidm.GOIDMServiceServer, error) {
	getDownloadTaskFileResponseBufferSizeInBytes, err := grpcConfig.GetDownloadTaskFile.GetResponseBufferSizeInBytes()
	if err != nil {
		return nil, err
	}
	return &Handler{
		accountLogic:      accountLogic,
		downloadTaskLogic: downloadTaskLogic,
		getDownloadTaskFileResponseBufferSizeInBytes: getDownloadTaskFileResponseBufferSizeInBytes,
	}, nil
}

func (a *Handler) getAuthTokenMetadata(ctx context.Context) string {
	metadata, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return ""
	}
	metadataValues := metadata.Get(AuthTokenMetadataName)
	if len(metadataValues) == 0 {
		return ""
	}
	return metadataValues[0]
}

func accountViewToProto(account logic.AccountView) *goidm.Account {
	return &goidm.Account{
		Id:          account.ID,
		AccountName: account.AccountName,
	}
}

func downloadTaskViewToProto(downloadTask *logic.DownloadTaskView) *goidm.DownloadTask {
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

// CreateAccount implements goidm.GOIDMServiceServer.
func (a *Handler) CreateAccount(ctx context.Context, request *goidm.CreateAccountRequest) (*goidm.CreateAccountResponse, error) {
	output, err := a.accountLogic.Register(ctx, logic.RegisterRequest{
		AccountName: request.GetAccountName(),
		Password:    request.GetPassword(),
	})
	if err != nil {
		return nil, err
	}
	return &goidm.CreateAccountResponse{
		AccountId: output.ID,
	}, nil
}

// CreateDownloadTask implements goidm.GOIDMServiceServer.
func (a *Handler) CreateDownloadTask(ctx context.Context, request *goidm.CreateDownloadTaskRequest) (*goidm.CreateDownloadTaskResponse, error) {
	output, err := a.downloadTaskLogic.CreateTask(ctx, a.getAuthTokenMetadata(ctx), logic.CreateDownloadTaskCmd{
		DownloadType: request.GetDownloadType(),
		URL:          request.GetUrl(),
	})
	if err != nil {
		return nil, err
	}
	return &goidm.CreateDownloadTaskResponse{
		DownloadTask: downloadTaskViewToProto(output),
	}, nil
}

// CreateSession implements goidm.GOIDMServiceServer.
func (a *Handler) CreateSession(ctx context.Context, request *goidm.CreateSessionRequest) (*goidm.CreateSessionResponse, error) {
	output, err := a.accountLogic.Login(ctx, logic.LoginRequest{
		AccountName: request.GetAccountName(),
		Password:    request.GetPassword(),
	})
	if err != nil {
		return nil, err
	}
	err = grpc.SetHeader(ctx, metadata.Pairs(AuthTokenMetadataName, output.Token))
	if err != nil {
		return nil, err
	}
	return &goidm.CreateSessionResponse{
		Account: accountViewToProto(output.Account),
	}, nil
}

// DeleteDownloadTask implements goidm.GOIDMServiceServer.
func (a *Handler) DeleteDownloadTask(ctx context.Context, request *goidm.DeleteDownloadTaskRequest) (*goidm.DeleteDownloadTaskResponse, error) {
	if err := a.downloadTaskLogic.DeleteTask(ctx, a.getAuthTokenMetadata(ctx), request.GetDownloadTaskId()); err != nil {
		return nil, err
	}
	return &goidm.DeleteDownloadTaskResponse{}, nil
}

// GetDownloadTaskFile implements goidm.GOIDMServiceServer.
func (a *Handler) GetDownloadTaskFile(request *goidm.GetDownloadTaskFileRequest, server goidm.GOIDMService_GetDownloadTaskFileServer) error {
	outputReader, err := a.downloadTaskLogic.FetchFile(server.Context(), a.getAuthTokenMetadata(server.Context()), request.GetDownloadTaskId())
	if err != nil {
		return err
	}
	defer outputReader.Close()
	for {
		dataBuffer := make([]byte, a.getDownloadTaskFileResponseBufferSizeInBytes)
		readByteCount, readErr := outputReader.Read(dataBuffer)
		if readByteCount > 0 {
			sendErr := server.Send(&goidm.GetDownloadTaskFileResponse{
				Data: dataBuffer[:readByteCount],
			})
			if sendErr != nil {
				return sendErr
			}
			continue
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return readErr
		}
	}
	return nil
}

// GetDownloadTaskList implements goidm.GOIDMServiceServer.
func (a *Handler) GetDownloadTaskList(ctx context.Context, request *goidm.GetDownloadTaskListRequest) (*goidm.GetDownloadTaskListResponse, error) {
	output, err := a.downloadTaskLogic.ListTasks(ctx, a.getAuthTokenMetadata(ctx), logic.ListDownloadTasksQuery{
		Offset: request.GetOffset(),
		Limit:  request.GetLimit(),
	})
	if err != nil {
		return nil, err
	}
	downloadTaskList := make([]*goidm.DownloadTask, 0, len(output.DownloadTaskList))
	for _, item := range output.DownloadTaskList {
		downloadTaskList = append(downloadTaskList, downloadTaskViewToProto(item))
	}
	return &goidm.GetDownloadTaskListResponse{
		DownloadTaskList:       downloadTaskList,
		TotalDownloadTaskCount: output.TotalDownloadTaskCount,
	}, nil
}

// UpdateDownloadTask implements goidm.GOIDMServiceServer.
func (a *Handler) UpdateDownloadTask(ctx context.Context, request *goidm.UpdateDownloadTaskRequest) (*goidm.UpdateDownloadTaskResponse, error) {
	output, err := a.downloadTaskLogic.UpdateTask(ctx, a.getAuthTokenMetadata(ctx), logic.UpdateDownloadTaskCmd{
		DownloadTaskID: request.GetDownloadTaskId(),
		URL:            request.GetUrl(),
	})
	if err != nil {
		return nil, err
	}
	return &goidm.UpdateDownloadTaskResponse{
		DownloadTask: downloadTaskViewToProto(output),
	}, nil
}
