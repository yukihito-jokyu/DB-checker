package wails

import (
	"context"
	"github.com/yukihito-jokyu/DB-checker/internal/config"
	applogger "github.com/yukihito-jokyu/DB-checker/internal/logger"
	"github.com/yukihito-jokyu/DB-checker/internal/usecase"
	"sync"
)

type AppHandler struct {
	logger                applogger.Logger
	configStore           *config.Store
	appUseCase            *usecase.AppUseCase
	verificationScenarios *usecase.VerificationScenarioUseCase
	workspaceSQL          *usecase.WorkspaceSQLUseCase
	statisticsMu          sync.Mutex
	statisticsCancel      context.CancelFunc
	statisticsRequestID   uint64
}

// アプリハンドラー生成
func NewAppHandler(logger applogger.Logger, configStore *config.Store, appUseCase *usecase.AppUseCase, verificationScenarioUseCases ...*usecase.VerificationScenarioUseCase) *AppHandler {
	var verificationScenarioUseCase *usecase.VerificationScenarioUseCase
	if len(verificationScenarioUseCases) > 0 {
		verificationScenarioUseCase = verificationScenarioUseCases[0]
	}

	return &AppHandler{
		logger:                logger,
		configStore:           configStore,
		appUseCase:            appUseCase,
		verificationScenarios: verificationScenarioUseCase,
	}
}

// 全ユースケース指定アプリハンドラー生成
func NewAppHandlerWithUseCases(logger applogger.Logger, configStore *config.Store, appUseCase *usecase.AppUseCase, verificationScenarioUseCase *usecase.VerificationScenarioUseCase, workspaceSQLUseCase *usecase.WorkspaceSQLUseCase) *AppHandler {
	handler := NewAppHandler(logger, configStore, appUseCase, verificationScenarioUseCase)
	handler.workspaceSQL = workspaceSQLUseCase

	return handler
}
