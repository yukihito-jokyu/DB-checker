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
	eventEmitter          EventEmitter
	statisticsMu          sync.Mutex
	statisticsCancel      context.CancelFunc
	statisticsRequestID   uint64
	verificationRunMu     sync.Mutex
	verificationRunCancel map[string]context.CancelFunc
}

type EventEmitter func(string, any)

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
		verificationRunCancel: make(map[string]context.CancelFunc),
	}
}

// 全ユースケース指定アプリハンドラー生成
func NewAppHandlerWithUseCases(logger applogger.Logger, configStore *config.Store, appUseCase *usecase.AppUseCase, verificationScenarioUseCase *usecase.VerificationScenarioUseCase, workspaceSQLUseCase *usecase.WorkspaceSQLUseCase, eventEmitters ...EventEmitter) *AppHandler {
	handler := NewAppHandler(logger, configStore, appUseCase, verificationScenarioUseCase)
	handler.workspaceSQL = workspaceSQLUseCase
	if len(eventEmitters) > 0 {
		handler.eventEmitter = eventEmitters[0]
	}

	return handler
}

// Wailsイベント発行
func (h *AppHandler) emitEvent(name string, payload any) {
	if h.eventEmitter == nil {
		return
	}

	h.eventEmitter(name, payload)
}
