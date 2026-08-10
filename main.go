package main

import (
	"context"
	"embed"
	"log/slog"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	apperr "github.com/yukihito-jokyu/DB-checker/internal/errors"
	wailshandler "github.com/yukihito-jokyu/DB-checker/internal/handler/wails"
	applogger "github.com/yukihito-jokyu/DB-checker/internal/logger"
	"github.com/yukihito-jokyu/DB-checker/internal/repository"
	"github.com/yukihito-jokyu/DB-checker/internal/usecase"
)

//go:embed all:frontend/dist
var assets embed.FS

// アプリケーション起動
func main() {
	app := NewApp()
	logger := applogger.New(slog.LevelInfo)
	configStore, err := newApplicationConfigStore()
	if err != nil {
		logger.Error(context.Background(), "config store initialization failed", err)

		return
	}
	if err := configStore.Initialize(); err != nil {
		logger.Error(context.Background(), "config initialization failed", err)

		return
	}
	appRepository := newApplicationRepository(configStore)
	appUseCase := usecase.NewAppUseCase(appRepository)
	verificationScenarioRepository := repository.NewSQLiteVerificationScenarioRepository(configStore.Directory())
	if !initializeVerificationScenarioStore(context.Background(), logger, verificationScenarioRepository) {
		return
	}
	verificationWorkspaceRepository := repository.NewVerificationWorkspaceRepository(appRepository)
	verificationScenarioUseCase := usecase.NewVerificationScenarioUseCaseWithExecution(appRepository, verificationScenarioRepository, appRepository, repository.NewVerificationRunExecutionRepository(appRepository), verificationWorkspaceRepository)
	workspaceSQLUseCase := usecase.NewWorkspaceSQLUseCase(repository.NewWorkspaceSQLRepository(appRepository, verificationScenarioRepository))
	appHandler := wailshandler.NewAppHandlerWithUseCases(logger, configStore, appUseCase, verificationScenarioUseCase, workspaceSQLUseCase, func(name string, payload any) {
		if app.ctx == nil {
			return
		}

		runtime.EventsEmit(app.ctx, name, payload)
	})

	err = wails.Run(&options.App{
		Title:  "DB-checker",
		Width:  1024,
		Height: 768,
		Mac: &mac.Options{
			DisableZoom: false,
		},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{
			R: 27,
			G: 38,
			B: 54,
			A: 1,
		},
		OnStartup: app.startup,
		Bind: []interface{}{
			appHandler,
		},
	})
	if err != nil {
		logger.Error(context.Background(), "wails run failed", err)
	}
}

type verificationScenarioStoreInitializer interface {
	Initialize(context.Context) error
}

// シナリオストア起動時初期化
func initializeVerificationScenarioStore(ctx context.Context, logger applogger.Logger, store verificationScenarioStoreInitializer) bool {
	if err := store.Initialize(ctx); err != nil {
		logger.ErrorCode(ctx, "verification scenario store initialization failed", string(apperr.CodeScenarioStoreFailed))

		return false
	}

	return true
}
