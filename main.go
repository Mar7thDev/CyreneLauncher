package main

import (
	"embed"
	_ "embed"

	accountService "cyrene-launcher/internal/account-service"
	appService "cyrene-launcher/internal/app-service"
	consoleService "cyrene-launcher/internal/console-service"
	diffService "cyrene-launcher/internal/diff-service"
	fsService "cyrene-launcher/internal/fs-service"
	gitService "cyrene-launcher/internal/git-service"
	handbookService "cyrene-launcher/internal/handbook-service"
	languageService "cyrene-launcher/internal/language-service"
	march7thHoneyService "cyrene-launcher/internal/march7thhoney-service"
	newsService "cyrene-launcher/internal/news-service"

	"cyrene-launcher/pkg/constant"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var assets embed.FS

//go:embed all:assets
var tools embed.FS

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func extractFile(embedPath, outPath string) error {
	data, err := tools.ReadFile(embedPath)
	if err != nil {
		return fmt.Errorf("can't read file embed %s: %w", embedPath, err)
	}

	if err := os.MkdirAll(filepath.Dir(outPath), 0755); err != nil {
		return fmt.Errorf("can't create directory %s: %w", filepath.Dir(outPath), err)
	}

	return os.WriteFile(outPath, data, 0755)
}

func main() {
	// Every data path is relative to the launcher, but a shortcut or an elevated start may use another working folder.
	if exePath, err := os.Executable(); err == nil {
		if err := os.Chdir(filepath.Dir(exePath)); err != nil {
			fmt.Println("can't switch to the launcher folder:", err)
		}
	}

	// Extract required files
	for outPath, embedPath := range constant.RequiredFiles {
		if !fileExists(outPath.String()) {
			err := extractFile(embedPath, outPath.String())
			if err != nil {
				fmt.Println("can't copy file:", err)
			}
		}
	}

	// Remove old executable
	exePath, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exePath)
		base := filepath.Base(exePath)
		oldPath := filepath.Join(dir, "."+base+".old")

		fmt.Println("Old executable path:", oldPath)
		os.Remove(oldPath)
	}
	// Load app icon once, reused for the window (taskbar / titlebar / alt-tab)
	// and the system tray.
	iconBytes, _ := tools.ReadFile("assets/appicon.png")

	// HSR-Patch builds the hook DLL used by March7thHoney mode. The DLL
	// resolves the game client's IL2CPP layout during initialization.
	dllBytes, _ := tools.ReadFile("assets/CyreneHook.dll")

	// Shared account service: the local-server launch hands its login token (if any) to honey.
	acct := accountService.New(constant.WebBaseURL)

	// Create application
	app := application.New(application.Options{
		Name:        "cyrene-launcher",
		Description: "Cyrene Launcher",
		Icon:        iconBytes,
		Services: []application.Service{
			application.NewService(&fsService.FSService{}),
			application.NewService(&languageService.LanguageService{}),
			application.NewService(&gitService.GitService{}),
			application.NewService(&diffService.DiffService{}),
			application.NewService(&appService.AppService{}),
			application.NewService(&newsService.NewsService{}),
			application.NewService(&consoleService.ConsoleService{}),
			application.NewService(&handbookService.HandbookService{}),
			application.NewService(march7thHoneyService.New(dllBytes, acct)),
			application.NewService(acct),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})

	// Create window
	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: "Cyrene Launcher",
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 50,
			Backdrop:                application.MacBackdropTranslucent,
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(252, 242, 248),
		Width:            1280,
		Height:           720,
		URL:              "/",
		DevToolsEnabled:  true,
		Frameless:        true,
		DisableResize:    true,
	})

	systemTray := app.SystemTray.New()
	systemTray.SetIcon(iconBytes)
	systemTray.SetTooltip("Cyrene Launcher")

	// Attach the window to the system tray
	menu := application.NewMenu()
	menu.Add("Open").OnClick(func(ctx *application.Context) {
		window.Show()
	})
	menu.Add("Quit").OnClick(func(ctx *application.Context) {
		app.Quit()
	})

	systemTray.SetMenu(menu)
	
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		app.Event.Emit("window:close")
		e.Cancel()
	})

	err = app.Run()
	if err != nil {
		log.Fatal(err)
	}
}
